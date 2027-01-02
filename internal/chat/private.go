package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	Deleted bool
	ID      string `json:",omitempty"`

	Until int64 `json:",omitempty"`
	Ref   history.Ref
	Sent  bool
	State string
}
type directLog struct {
	Pinned, Muted bool
	FirstUnread   int

	Out, Reads    queue
	Count, Unread int
	Updated       int64
	Name          string
	Verified      bool
}
type DirectRow struct {
	Display
	directMessage
	QueuedUntil int64
	Number      int
	Sent        bool
	State       string
}

func randomID() string                     { var id [16]byte; rand.Read(id[:]); return hex.EncodeToString(id[:]) }
func privateKey(id string, pos int) string { return fmt.Sprintf("private/%s/%d", id, pos) }
func readDirect(tx *history.Tx, id string, pos int) (DirectRow, error) {
	var ref directRef
	ok, e := tx.Get(privateKey(id, pos), &ref)
	if e != nil || !ok {
		return DirectRow{}, history.ErrLocked
	}
	if ref.Deleted {
		return DirectRow{Display: Display{Deleted: true}, Number: pos, Sent: ref.Sent, directMessage: directMessage{ID: ref.ID}}, nil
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
			if e = n.displayDirect(tx, id, &row); e != nil {
				return e
			}
			if !row.Hidden && !row.Deleted {
				rows = append(rows, row)
			}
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
	muted := false
	silent := false
	actor := id
	if sent {
		actor = n.Self()
	}
	c := parseChange(m.Text)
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
			if e != nil || !row.Deleted && row.directMessage != m || row.Sent != sent {
				return denied
			}
			return nil
		}
		log.Count++
		log.Updated = time.Now().UnixMilli()
		if pending && (!trusted || !log.Verified) || !sent && m.At > 0 && !log.Verified {
			return denied
		}
		muted = log.Muted
		if e := applyChange(tx, id, actor, c, log.Count); e != nil {
			return e
		}
		state := ""
		if !sent {
			var current changes
			if _, err := tx.Get(changeKey(id, actor+"/"+m.ID), &current); err != nil {
				return err
			}
			if current.Recalled {
				state = "Recalled"
				silent = true
			} else if c.hidden() {
				state = "Read"
			} else {
				if log.Unread == 0 {
					log.FirstUnread = log.Count
				}
				log.Unread++
			}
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
		if e = recordCopy(tx, id, log.Count); e != nil {
			return e
		}
		if c.hidden() {
			author, target, _ := strings.Cut(c.target, "/")
			tag := "in/" + id + "/"
			if author == n.Self() {
				tag = "sent/" + id + "/"
			}
			var parent int
			if ok, e := tx.Get(tag+target, &parent); e != nil {
				return e
			} else if ok {
				if c.kind == "recall" && actor == author && !sent {
					var state changes
					if _, err := tx.Get(changeKey(id, c.target), &state); err != nil {
						return err
					}
					var ref directRef
					if ok, err := tx.Get(privateKey(id, parent), &ref); !ok || err != nil {
						return history.ErrLocked
					}
					if state.Recalled && !ref.Deleted && ref.State == "" {
						ref.State = "Recalled"
						if err := consumeUnread(tx, id, &log, parent, ref); err != nil {
							return err
						}
					}
				}
				if e = recordCopy(tx, id, parent); e != nil {
					return e
				}
			}
		}
		fresh = true
		return tx.Put("log/"+id, log)
	})
	if e == nil && fresh {
		n.revision.Add(1)
		if c.hidden() || silent {
			return false, nil
		}
		n.extensions.Publish(n.ctx, extension.Message{Muted: muted, ID: id, Outgoing: sent, At: time.Now()})
	}
	return fresh, e
}
