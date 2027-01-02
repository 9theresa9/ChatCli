package chat

import (
	"encoding/hex"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"time"
)

// Queues contain local positions, not a second copy of the text. Acknowledgments
// advance exactly one head and only on its authenticated recipient's link.
type queue struct{ Head, Tail uint64 }

func (q *queue) push(tx *history.Tx, key string, pos int) error {
	q.Tail++
	return tx.Put(fmt.Sprintf("%s/%d", key, q.Tail), pos)
}
func (q queue) front(tx *history.Tx, key string) (int, error) {
	if q.Head == q.Tail {
		return 0, nil
	}
	var pos int
	ok, e := tx.Get(fmt.Sprintf("%s/%d", key, q.Head+1), &pos)
	if !ok || e != nil || pos < 1 {
		return 0, history.ErrLocked
	}
	return pos, nil
}
func (q *queue) pop(tx *history.Tx, key string) error {
	q.Head++
	return tx.Remove(fmt.Sprintf("%s/%d", key, q.Head))
}

type mailPage struct {
	Mirror                   *mirrorPage    `json:",omitempty"`
	LocalRelay               bool           `json:",omitempty"`
	Relay                    *mailbox.Frame `json:",omitempty"`
	RelayKeys                *announcement  `json:",omitempty"`
	Name                     string
	Message                  *directMessage
	Delivered, Read, ReadAck string
	File                     *transfer.Packet
}

func (n *Client) mailOut(id string) (mailPage, error) {
	n.mu.Lock()
	p := mailPage{Name: n.name}
	n.mu.Unlock()
	e := n.vault.View(func(tx *history.Tx) error {
		var l directLog
		if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || !l.Verified {
			return denied
		}
		pos, e := l.Out.front(tx, "out/"+id)
		if e != nil {
			return e
		}
		if pos > 0 {
			row, e := readDirect(tx, id, pos)
			if e != nil || !row.Sent {
				return history.ErrLocked
			}
			p.Message = &row.directMessage
		}
		pos, e = l.Reads.front(tx, "reads/"+id)
		if e != nil {
			return e
		}
		if pos > 0 {
			row, e := readDirect(tx, id, pos)
			if e != nil || row.Sent {
				return history.ErrLocked
			}
			p.Read = row.ID
		}
		return nil
	})
	return p, e
}
func (n *Client) applyAck(id string, p mailPage) error {
	return n.vault.Update(func(tx *history.Tx) error {
		var l directLog
		if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || !l.Verified {
			return denied
		}
		changed := false
		if l.Name != p.Name {
			l.Name = p.Name
			changed = true
		}
		if p.Delivered != "" {
			pos, e := l.Out.front(tx, "out/"+id)
			if e != nil {
				return e
			}
			if pos > 0 {
				row, e := readDirect(tx, id, pos)
				if e != nil {
					return e
				}
				if row.ID == p.Delivered {
					if e = l.Out.pop(tx, "out/"+id); e != nil {
						return e
					}
					if e = setStatus(tx, id, pos, "Delivered"); e != nil {
						return e
					}
					changed = true
				}
			}
		}
		if p.Read != "" {
			var pos int
			ok, e := tx.Get("sent/"+id+"/"+p.Read, &pos)
			if e != nil || !ok {
				return denied
			}
			if e = setStatus(tx, id, pos, "Read"); e != nil {
				return e
			}
		}
		if p.ReadAck != "" {
			pos, e := l.Reads.front(tx, "reads/"+id)
			if e != nil {
				return e
			}
			if pos > 0 {
				row, e := readDirect(tx, id, pos)
				if e != nil {
					return e
				}
				if row.ID == p.ReadAck {
					if e = l.Reads.pop(tx, "reads/"+id); e != nil {
						return e
					}
					changed = true
				}
			}
		}
		if changed {
			return tx.Put("log/"+id, l)
		}
		return nil
	})
}
func setStatus(tx *history.Tx, id string, pos int, state string) error {
	var ref directRef
	key := privateKey(id, pos)
	if ok, e := tx.Get(key, &ref); e != nil || !ok || !ref.Sent {
		return denied
	}
	if ref.State == "Read" || ref.State == state {
		return nil
	}
	if ref.Deleted {
		return nil
	}
	if e := recordCopy(tx, id, pos); e != nil {
		return e
	}
	ref.State = state
	return tx.Put(key, ref)
}
func (n *Client) MarkRead(pos int) bool {
	return n.MarkSeen(n.Focus(), pos)
}
func (n *Client) MarkSeen(id string, pos int) bool {
	if n.vault == nil || id == "" || pos < 1 {
		return false
	}
	e := n.vault.Update(func(tx *history.Tx) error {
		var l directLog
		var ref directRef
		key := privateKey(id, pos)
		if ok, e := tx.Get("log/"+id, &l); !ok || e != nil || !l.Verified {
			return denied
		}
		if ok, e := tx.Get(key, &ref); !ok || e != nil || ref.Sent || ref.Deleted {
			return denied
		}
		if ref.State == "Recalled" {
			return denied
		}
		if ref.State == "Read" {
			return nil
		}
		row, e := readDirect(tx, id, pos)
		if e != nil {
			return e
		}
		if row.At > 0 {
			if e = l.Reads.push(tx, "reads/"+id, pos); e != nil {
				return e
			}
		}
		if e := recordCopy(tx, id, pos); e != nil {
			return e
		}
		if err := schedule(tx, id, pos); err != nil {
			return err
		}
		ref.State = "Read"
		if e = consumeUnread(tx, id, &l, pos, ref); e != nil {
			return e
		}
		return tx.Put("log/"+id, l)
	})
	if e == nil {
		n.revision.Add(1)
	}
	return e == nil
}
func validLabel(name string) bool {
	return name == "" || textsafe.Printable(name, 96) && len([]rune(name)) <= 24
}
func validMail(m directMessage) bool {
	raw, e := hex.DecodeString(m.ID)
	return len(raw) == 16 && e == nil && m.At > 0 && m.At < 253402300800000 && validLabel(m.Name) && textsafe.Printable(m.Text, network.MaxText)
}
func (n *Client) mailLoop(s *session, first bool, files *transfer.Link) {
	id := s.id
	var relay *mailbox.Link
	defer func() {
		if relay != nil {
			n.office.detach(id, relay)
		}
	}()
	var mirror *mirrorPage
	var delivered, readAck, remoteName string
	init := true
	for {
		page, e := n.mailOut(id)
		if e != nil {
			return
		}
		page.LocalRelay = true
		page.RelayKeys = n.office.advertise(id)
		page.Delivered = delivered
		page.ReadAck = readAck
		page.File = files.Next()
		if page.File == nil && page.Message == nil {
			if e = n.vault.View(func(tx *history.Tx) error {
				var err error
				page.Mirror, err = mirrorOut(tx, id, mirror, n)
				return err
			}); e != nil {
				return
			}
		}
		// Leave room for JSON expansion inside the 60 KB private round.
		if relay != nil && len(encoded(page)) <= 32000 {
			page.Relay = relay.Next()
		}
		var p mailPage
		if network.Round(s.Conn, first, page, &p) != nil || !validLabel(p.Name) || len(p.Delivered) > 32 || len(p.Read) > 32 || len(p.ReadAck) > 32 {
			return
		}
		if _, ok := n.Snapshot().Friends[id]; !ok {
			return
		}
		if e := n.acceptCopy(id, p.Mirror); e != nil {
			return
		}
		mirror = p.Mirror
		if relay == nil && p.LocalRelay {
			relay = n.office.attach(id)
		}
		if n.negotiate(id, p.RelayKeys) != nil || relay != nil && relay.Receive(n.vault, id, p.Relay) != nil {
			return
		}
		if init || remoteName != p.Name || p.Delivered != "" || p.Read != "" || p.ReadAck != "" {
			if n.applyAck(id, p) != nil {
				return
			}
			n.revision.Add(1)
			if init || remoteName != p.Name {
				if warning := n.IdentityWarning(id, p.Name); warning != "" {
					n.emit(Event{Kind: Notice, Text: warning})
				}
			}
			init = false
			remoteName = p.Name
		}
		delivered = ""
		readAck = p.Read
		if p.Message != nil {
			if !validMail(*p.Message) {
				return
			}
			fresh, err := n.persist(id, *p.Message, false, false)
			if err != nil {
				n.emit(Event{Text: "Could not save private message. Check disk space."})
				return
			}
			delivered = p.Message.ID
			if fresh {
				color := int(p.Message.Color)
				if color == 0 {
					color = s.color
				}
				n.emit(Event{Kind: Message, From: id, Text: labelText(*p.Message), Color: color})
			}
		}
		if p.File != nil {
			files.Receive(p.File)
			if p.File.Op == "offer" && files.Pending() {
				n.emit(Event{Text: "Incoming file from " + id + ". Use /chats and /files."})
			}
		}
		delay := 180 * time.Millisecond
		if page.Message != nil || p.Message != nil || p.Read != "" || page.Read != "" || page.Mirror != nil && page.Mirror.Index != 0 || mirror != nil && mirror.Index != 0 {
			delay = 25 * time.Millisecond
		}
		if page.File != nil || p.File != nil || page.Relay != nil || p.Relay != nil {
			delay = 3 * time.Millisecond
		}
		select {
		case <-n.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func labelText(m directMessage) string {
	s := m.Text
	if m.Name != "" {
		s = m.Name + ": " + s
	}
	if m.At > 0 {
		return time.UnixMilli(m.At).Local().Format("2006-01-02 15:04:05") + " " + s
	}
	return "[unknown time] " + s
}

// A withdrawal clears the unread badge without claiming the message was read.
func consumeUnread(tx *history.Tx, id string, l *directLog, pos int, ref directRef) error {
	if err := tx.Put(privateKey(id, pos), ref); err != nil {
		return err
	}
	l.Unread = max(0, l.Unread-1)
	if l.Unread == 0 {
		l.FirstUnread = 0
		return nil
	}
	if l.FirstUnread != pos && l.FirstUnread != 0 {
		return nil
	}
	for i := max(l.FirstUnread, 1); i <= l.Count; i++ {
		var next directRef
		if ok, err := tx.Get(privateKey(id, i), &next); err != nil || !ok {
			return history.ErrLocked
		}
		if !next.Deleted && !next.Sent && next.State != "Read" && next.State != "Recalled" {
			l.FirstUnread = i
			return nil
		}
	}
	return history.ErrLocked
}
