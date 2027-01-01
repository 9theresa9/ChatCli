package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/history"
)

// Zero means a legacy record with no color. An explicit wire value must
// name a palette entry, never a terminal escape or a raw ANSI color.
type mailColor int

func (c *mailColor) UnmarshalJSON(raw []byte) error {
	var i int
	if json.Unmarshal(raw, &i) != nil || i < 1 || i > 10 {
		return errors.New("invalid message color")
	}
	*c = mailColor(i)
	return nil
}

type directMessage struct {
	Color          mailColor `json:"Color,omitempty"`
	ID, Text, Name string
	At             int64
}
type directRef struct {
	Until int64 `json:",omitempty"`
	Ref   history.Ref
	Sent  bool
	State string
}
type directLog struct {
	Out, Reads    queue
	Count, Unread int
	Updated       int64
	Name          string
	Verified      bool
}
type DirectRow struct {
	directMessage
	QueuedUntil int64
	Number      int
	Sent        bool
	State       string
}

func randomID() string { var id [16]byte; rand.Read(id[:]); return hex.EncodeToString(id[:]) }
func openPrivate(dir, self string, pass []byte) (*history.Store, error) {
	path := filepath.Join(dir, "private.db")
	var s *history.Store
	var e error
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		s, e = history.Create(path, pass, []byte(self))
	} else {
		var meta []byte
		s, meta, e = history.Unlock(path, pass, nil)
		if e == nil && string(meta) != self {
			s.Close()
			return nil, errors.New("Private history belongs to another device")
		}
	}
	if e != nil {
		return nil, e
	}
	if e = s.Index(nil); e != nil {
		s.Close()
		return nil, e
	}
	return s, nil
}
func privateKey(id string, pos int) string { return fmt.Sprintf("private/%s/%d", id, pos) }
func readDirect(tx *history.Tx, id string, pos int) (DirectRow, error) {
	var ref directRef
	ok, e := tx.Get(privateKey(id, pos), &ref)
	if e != nil || !ok {
		return DirectRow{}, history.ErrLocked
	}
	raw, e := tx.Read(ref.Ref)
	if e != nil {
		return DirectRow{}, e
	}
	defer clear(raw)
	row := DirectRow{Number: pos, Sent: ref.Sent, State: ref.State}
	if row.State == "Queued" {
		row.QueuedUntil = ref.Until
	}
	if row.State == "Queued" && ref.Until <= time.Now().Unix() {
		row.State = "Pending"
	}
	if json.Unmarshal(raw, &row.directMessage) != nil {
		return DirectRow{}, history.ErrLocked
	}
	return row, nil
}
func (n *Client) directHistory(id string, end, limit int) ([]DirectRow, error) {
	if n.vault == nil || id == "" {
		return nil, nil
	}
	var rows []DirectRow
	e := n.vault.View(func(tx *history.Tx) error {
		var log directLog
		if _, e := tx.Get("log/"+id, &log); e != nil {
			return e
		}
		if end <= 0 || end > log.Count {
			end = log.Count
		}
		for i := max(1, end-min(limit, 100)+1); i <= end; i++ {
			row, e := readDirect(tx, id, i)
			if e != nil {
				return e
			}
			rows = append(rows, row)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return rows, nil
}
func (n *Client) saveDirect(id string, m directMessage, sent bool) error {
	_, e := n.persist(id, m, sent, false)
	return e
}
func (n *Client) persist(id string, m directMessage, sent, pending bool) (bool, error) {
	if n.vault == nil {
		n.extensions.Publish(n.ctx, extension.Message{ID: id, Outgoing: sent, At: time.Now()})
		return true, nil
	}
	_, trusted := n.Snapshot().Friends[id]
	fresh := false
	e := n.vault.Update(func(tx *history.Tx) error {
		var log directLog
		if _, e := tx.Get("log/"+id, &log); e != nil {
			return e
		}
		tag := "in/" + id + "/" + m.ID
		if sent {
			tag = "sent/" + id + "/" + m.ID
		}
		var prior int
		if ok, e := tx.Get(tag, &prior); e != nil {
			return e
		} else if ok {
			row, e := readDirect(tx, id, prior)
			if e != nil || row.directMessage != m || row.Sent != sent {
				return denied
			}
			return nil
		}
		log.Count++
		log.Updated = time.Now().UnixMilli()
		if pending && (!trusted || !log.Verified) || !sent && m.At > 0 && !log.Verified {
			return denied
		}
		state := ""
		if !sent {
			log.Unread++
			if m.At == 0 {
				log.Name = m.Name
			}
		} else if pending {
			state = "Pending"
			if e := log.Out.push(tx, "out/"+id, log.Count); e != nil {
				return e
			}
		}
		raw := encoded(m)
		defer clear(raw)
		ref, e := tx.Archive(sent, "Chat", raw)
		if e != nil {
			return e
		}
		if e = tx.Put(privateKey(id, log.Count), directRef{Ref: ref, Sent: sent, State: state}); e != nil {
			return e
		}
		if e = tx.Put(tag, log.Count); e != nil {
			return e
		}
		fresh = true
		return tx.Put("log/"+id, log)
	})
	if e == nil && fresh {
		n.revision.Add(1)
		n.extensions.Publish(n.ctx, extension.Message{ID: id, Outgoing: sent, At: time.Now()})
	}
	return fresh, e
}
