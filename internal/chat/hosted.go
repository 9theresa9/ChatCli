package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

type letter struct {
	Kind, ID string
	Text     *directMessage   `json:",omitempty"`
	File     *transfer.Packet `json:",omitempty"`
}

func (l letter) tag(key [32]byte) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%x/%s/%s", key, l.Kind, l.ID))))
}

type exchange struct {
	*subscription
	remote mailbox.Remote
	files  *transfer.Hub
}

func (x exchange) send(l letter, data []byte) (int64, error) {
	tag := l.tag(x.Keys.Remote)
	plain := encoded(l)
	defer clear(plain)
	i, e := x.Keys.Seal(x.remote.Sign, x.remote.Self, x.remote.Peer, tag, plain, data)
	if e != nil {
		return 0, e
	}
	items, e := x.remote.Do(x.ctx, "put", i)
	if e != nil {
		return 0, e
	}
	if len(items) != 1 || items[0].ID != tag || !items[0].Verify(x.remote.Self, x.remote.Peer) {
		return 0, mailbox.ErrInvalid
	}
	return items[0].Expiry, nil
}

// Give slow relays a finite share of the serial poller, including all
// receipt uploads and drops. Only the local copy has a round deadline.
func (n *Client) syncMailbox(id string, s *subscription) error {
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
	defer cancel()
	s.ctx = ctx
	n.mu.Lock()
	files := n.boxes[id]
	online := n.sessions[id] != nil
	n.mu.Unlock()
	if files == nil {
		return denied
	}
	x := exchange{s, mailbox.Remote{Origin: s.Origin, Self: n.Self(), Peer: id, Sign: n.office.key, HTTP: s.http}, files}
	incoming, e := x.remote.Do(s.ctx, "list", mailbox.Item{})
	if e != nil {
		return e
	}
	var issue error
	for _, i := range incoming {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		if err := n.receiveLetter(x, i); err != nil {
			issue = err
		}
	}
	if online || !s.Ready {
		return issue
	}
	rows, read, e := n.outgoing(id, s.First, &s.readCursor)
	if e != nil {
		return e
	}
	for _, r := range rows {
		if n.connected(id) {
			return issue
		}
		until, e := x.send(letter{Kind: "text", ID: r.ID, Text: &r.directMessage}, nil)
		if e != nil {
			return e
		}
		if e = n.hostedStatus(id, r.ID, "Queued", until); e != nil {
			return e
		}
	}
	if read.id != "" && !n.connected(id) {
		if _, e = x.send(letter{Kind: "read", ID: read.id}, nil); e != nil {
			return e
		}
		if e = n.ackRead(id, read); e != nil {
			return e
		}
	}
	if !n.connected(id) {
		p, data, e := files.MailUpload(s.Files)
		if e != nil {
			return e
		}
		if data != nil {
			defer clear(data)
			defer files.EndUpload(p.ID)
			until, e := x.send(letter{Kind: "file", ID: p.ID, File: &p}, data)
			if e != nil {
				return e
			}
			if e = files.MailResult(p.ID, "Queued", until); e != nil {
				return e
			}
			n.revision.Add(1)
		}
	}
	return issue
}
func (n *Client) connected(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.sessions[id] != nil || n.dialing[id] || !n.known[id]
}
func (n *Client) receiveLetter(x exchange, i mailbox.Item) error {
	id := x.remote.Peer
	raw, e := x.Keys.Open(i, id, n.Self())
	if e != nil {
		return e
	}
	defer clear(raw)
	var l letter
	if json.Unmarshal(raw, &l) != nil || i.ID != l.tag(x.Keys.Public) || len(l.ID) != 32 {
		return mailbox.ErrInvalid
	}
	if _, e = hex.DecodeString(l.ID); e != nil {
		return mailbox.ErrInvalid
	}
	reply := ""
	switch l.Kind {
	case "text":
		if l.Text == nil || l.Text.ID != l.ID || !validMail(*l.Text) {
			return mailbox.ErrInvalid
		}
		fresh, e := n.persist(id, *l.Text, false, false)
		if e != nil {
			return e
		}
		if fresh {
			// A full or detached terminal must not stall signed receipts.
			select {
			case n.events <- Event{Kind: Notice, Text: "Mailbox message saved. Open /chats."}:
			default:
			}
		}
		reply = "delivered"
	case "read", "delivered":
		state := "Delivered"
		if l.Kind == "read" {
			state = "Read"
		}
		if e = n.hostedStatus(id, l.ID, state, 0); e != nil {
			return e
		}
	case "file":
		if l.File == nil || l.File.ID != l.ID || i.Digest == [32]byte{} {
			return mailbox.ErrInvalid
		}
		answer, e := x.files.MailOffer(x.ctx, *l.File)
		if e != nil {
			return e
		}
		if answer == "accept" {
			items, e := x.remote.Do(x.ctx, "get", mailbox.Item{ID: i.ID})
			if e != nil {
				return e
			}
			if len(items) != 1 {
				return mailbox.ErrInvalid
			}
			data, e := x.Keys.OpenFile(i, items[0].Blob)
			if e != nil {
				return e
			}
			defer clear(data)
			answer, e = x.files.MailReceive(*l.File, data)
			if e != nil {
				return e
			}
		}
		if answer == "" {
			return nil
		}
		if answer != "done" && answer != "cancel" {
			return mailbox.ErrInvalid
		}
		reply = answer
	case "done", "cancel":
		state := "Delivered"
		if l.Kind == "cancel" {
			state = "Declined"
		}
		if e = x.files.MailResult(l.ID, state, 0); e != nil {
			return e
		}
	default:
		return mailbox.ErrInvalid
	}
	if reply != "" {
		if _, e = x.send(letter{Kind: reply, ID: l.ID}, nil); e != nil {
			return e
		}
	}
	_, e = x.remote.Do(x.ctx, "drop", mailbox.Item{ID: i.ID})
	return e
}

type pendingRead struct {
	index uint64
	id    string
}

// A bounded window prevents a disconnected mailbox from scanning the archive.
func (n *Client) outgoing(id string, first int, cursor *uint64) ([]DirectRow, pendingRead, error) {
	var rows []DirectRow
	var read pendingRead
	e := n.vault.View(func(t *history.Tx) error {
		var log directLog
		if ok, e := t.Get("log/"+id, &log); !ok || e != nil || !log.Verified {
			return denied
		}
		for q := log.Out; q.Head < log.Out.Tail && q.Head-log.Out.Head < 64 && len(rows) < 8; q.Head++ {
			pos, e := q.front(t, "out/"+id)
			if e != nil {
				return e
			}
			var ref directRef
			if ok, e := t.Get(privateKey(id, pos), &ref); !ok || e != nil {
				return history.ErrLocked
			}
			if ref.State != "Pending" {
				continue
			}
			r, e := readDirect(t, id, pos)
			if e != nil {
				return e
			}
			if r.Number > first && time.Since(time.UnixMilli(r.At)) < mailbox.Lifetime {
				rows = append(rows, r)
			}
		}
		// Skip direct-only entries without consuming them. Pause on an
		// eligible receipt until the relay confirms it or direct delivery wins.
		q := log.Reads
		q.Head = max(q.Head, *cursor)
		for inspected := 0; q.Head < q.Tail && inspected < 64; inspected++ {
			pos, e := q.front(t, "reads/"+id)
			if e != nil {
				return e
			}
			if pos > first {
				row, e := readDirect(t, id, pos)
				if e != nil {
					return e
				}
				if row.Sent {
					return history.ErrLocked
				}
				read = pendingRead{index: q.Head + 1, id: row.ID}
				break
			}
			q.Head++
			*cursor = q.Head
		}
		return nil
	})
	return rows, read, e
}
func (n *Client) ackRead(id string, read pendingRead) error {
	return n.vault.Update(func(t *history.Tx) error {
		var l directLog
		if ok, e := t.Get("log/"+id, &l); !ok || e != nil || !l.Verified {
			return denied
		}
		if read.index <= l.Reads.Head || read.index > l.Reads.Tail {
			return nil
		}
		key := "reads/" + id
		q := l.Reads
		q.Head = read.index - 1
		pos, e := q.front(t, key)
		if e != nil || pos == 0 {
			return e
		}
		r, e := readDirect(t, id, pos)
		if e != nil || r.ID != read.id {
			return e
		}
		// Fill the acknowledged slot with the direct-only head before
		// popping. This keeps the old queue format and costs one extra write.
		if q.Head != l.Reads.Head {
			head, err := l.Reads.front(t, key)
			if err != nil {
				return err
			}
			if err = t.Put(fmt.Sprintf("%s/%d", key, read.index), head); err != nil {
				return err
			}
		}
		if e = l.Reads.pop(t, key); e != nil {
			return e
		}
		return t.Put("log/"+id, l)
	})
}
func (n *Client) hostedStatus(id, msg, state string, until int64) error {
	e := n.vault.Update(func(t *history.Tx) error {
		var l directLog
		if ok, e := t.Get("log/"+id, &l); !ok || e != nil || !l.Verified {
			return denied
		}
		var pos int
		if ok, e := t.Get("sent/"+id+"/"+msg, &pos); !ok || e != nil {
			return denied
		}
		var ref directRef
		key := privateKey(id, pos)
		if ok, e := t.Get(key, &ref); !ok || e != nil || !ref.Sent {
			return denied
		}
		if state == "Queued" {
			if ref.State != "Pending" {
				return nil
			}
			ref.State, ref.Until = state, until
			return t.Put(key, ref)
		}
		if e := setStatus(t, id, pos, state); e != nil {
			return e
		}
		// Out-of-order signed receipts cannot acknowledge a gap.
		for l.Out.Head < l.Out.Tail {
			p, e := l.Out.front(t, "out/"+id)
			if e != nil {
				return e
			}
			var head directRef
			if ok, e := t.Get(privateKey(id, p), &head); !ok || e != nil {
				return history.ErrLocked
			}
			if head.State != "Delivered" && head.State != "Read" {
				break
			}
			if e = l.Out.pop(t, "out/"+id); e != nil {
				return e
			}
		}
		return t.Put("log/"+id, l)
	})
	if e == nil {
		n.revision.Add(1)
	}
	return e
}
