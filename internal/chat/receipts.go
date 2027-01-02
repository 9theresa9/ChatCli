package chat

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// The timestamp is part of the existing signed text so older clients can
// verify and relay it. It is the author's clock, not a trusted time source.
const stampLayout = "[2006-01-02T15:04:05.000Z] "

func splitStamp(text string) (int64, string) {
	if len(text) > len(stampLayout) {
		if t, e := time.Parse(stampLayout, text[:len(stampLayout)]); e == nil {
			return t.UnixMilli(), text[len(stampLayout):]
		}
	}
	return 0, text
}

type receipt struct {
	Seq    uint64
	Digest string
	Read   bool
}

func token(p Post) string { return fmt.Sprintf("%x", sha256.Sum256(p.Signature)) }

type audience map[string]int

func audienceKey(seq uint64) string { return fmt.Sprintf("audience/%d", seq) }
func (r *Room) receiptKey(id string) string {
	return fmt.Sprintf("ack/%s/%d", id, r.meta.List.Members[id].Since)
}
func (r *Room) enqueue(tx *history.Tx, p Post, read bool) error {
	key := r.receiptKey(p.Author)
	var q queue
	if _, e := tx.Get(key, &q); e != nil {
		return e
	}
	q.Tail++
	if e := tx.Put(fmt.Sprintf("%s/%d", key, q.Tail), receipt{p.Seq, token(p), read}); e != nil {
		return e
	}
	return tx.Put(key, q)
}
func (r *Room) track(tx *history.Tx, p Post) error {
	if at, _ := splitStamp(p.Text); at == 0 {
		return nil
	}
	if p.Author != r.self {
		return r.enqueue(tx, p, false)
	}
	a := audience{}
	for id := range r.meta.List.Members {
		if id != r.self && r.meta.List.allows(id, p.Version) {
			a[id] = 0
		}
	}
	return tx.Put(audienceKey(p.Seq), a)
}
func (r *Room) MarkRead(number int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || number < 1 || number > r.store.Count() {
		return false
	}
	p, e := r.read(number - 1)
	if e != nil {
		r.corrupt()
		return false
	}
	l := r.meta.List
	if p.Deleted || p.Author == r.self || !l.allows(r.self, p.Version) {
		return false
	}
	if err := r.displayPost(&p, number); err != nil || p.Hidden || p.Recalled || p.Deleted {
		return false
	}
	ok := r.store.Update(func(tx *history.Tx) error {
		key := "read/" + token(p)
		var done bool
		if _, e := tx.Get(key, &done); e != nil || done {
			return e
		}
		if e := dropUnread(tx, roomTarget(p)); e != nil {
			return e
		}
		// Legacy posts and departed authors have no live receipt route.
		if p.At != 0 && l.allows(p.Author, p.Version) {
			if e := r.enqueue(tx, p, true); e != nil {
				return e
			}
		}
		if e := schedule(tx, "room", number); e != nil {
			return e
		}
		return tx.Put(key, true)
	}) == nil
	if i := number - 1 - r.windowStart; ok && i >= 0 && i < len(r.window) {
		r.window[i].Seen = true
	}
	return ok
}
func frontReceipt(tx *history.Tx, key string) (queue, *receipt, error) {
	var q queue
	if _, e := tx.Get(key, &q); e != nil || q.Head == q.Tail {
		return q, nil, e
	}
	var m receipt
	if ok, e := tx.Get(fmt.Sprintf("%s/%d", key, q.Head+1), &m); !ok || e != nil {
		return q, nil, history.ErrLocked
	}
	return q, &m, nil
}

// The authenticated connection identifies the reader. Receipts are never
// forwarded. The signed message digest pins the group, author and sequence.
func (r *Room) applyReceipts(id string, pg roomPage) error {
	m, ack := pg.Receipt, pg.ReceiptAck
	if m == nil && ack == nil {
		return nil
	}
	if m != nil {
		pos, found, e := r.store.Lookup(r.self, m.Seq)
		if e != nil || !found {
			return denied
		}
		p, e := r.read(pos)
		if e != nil || token(p) != m.Digest || !r.meta.List.allows(id, p.Version) {
			return denied
		}
	}
	return r.store.Update(func(tx *history.Tx) error {
		if ack != nil {
			key := r.receiptKey(id)
			q, head, e := frontReceipt(tx, key)
			if e != nil {
				return e
			}
			if head != nil && *head == *ack {
				if e = q.pop(tx, key); e != nil {
					return e
				}
				if e = tx.Put(key, q); e != nil {
					return e
				}
			}
		}
		if m == nil {
			return nil
		}
		key := audienceKey(m.Seq)
		var a audience
		ok, e := tx.Get(key, &a)
		if e != nil {
			return e
		}
		if !ok {
			return nil
		}
		prior, member := a[id]
		if !member {
			return denied
		}
		state := 1
		if m.Read {
			state = 2
		}
		if state <= prior {
			return nil
		}
		a[id] = state
		return tx.Put(key, a)
	})
}
func (r *Room) decorate(p *Post, pos int) error {
	p.Number = pos
	if e := r.displayPost(p, pos); e != nil {
		return e
	}
	if !p.Hidden && !p.Deleted && p.Author != r.self {
		return r.store.View(func(tx *history.Tx) error { _, e := tx.Get("read/"+token(*p), &p.Seen); return e })
	}
	if p.At == 0 || p.Author != r.self {
		return nil
	}
	return r.counters(p)
}
func (r *Room) counters(p *Post) error {
	p.Delivered = 0
	p.Read = 0
	return r.store.View(func(tx *history.Tx) error {
		var a audience
		if _, e := tx.Get(audienceKey(p.Seq), &a); e != nil {
			return e
		}
		p.Recipients = len(a)
		for _, s := range a {
			if s >= 1 {
				p.Delivered++
			}
			if s == 2 {
				p.Read++
			}
		}
		return nil
	})
}
