package chat

import (
	"fmt"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Keep authenticated IDs and sequence positions for replay protection, but
// retire the archive pointers. Never renumber posts, receipts or sync cursors.
func erase(tx *history.Tx, scope, target string, num int) error {
	if scope == "room" {
		if err := dropUnread(tx, target); err != nil {
			return err
		}
	}
	if err := tx.Remove(fmt.Sprintf("star/%s/%d", scope, num)); err != nil {
		return err
	}
	return tx.Put(changeKey(scope, target), changes{Deleted: true})
}

func prune(tx *history.Tx, key string, q *queue, removed map[int]bool) error {
	old := *q
	q.Tail = q.Head
	for ; old.Head < old.Tail; old.Head++ {
		pos, err := old.front(tx, key)
		if err != nil {
			return err
		}
		if err = tx.Remove(fmt.Sprintf("%s/%d", key, old.Head+1)); err != nil {
			return err
		}
		if !removed[pos] {
			if err = q.push(tx, key, pos); err != nil {
				return err
			}
		}
	}
	return nil
}

func (n *Client) erasePrivate(tx *history.Tx, id string, num int) error {
	var l directLog
	if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || num < 0 || num > l.Count {
		return ErrReplyNumber
	}
	target := ""
	if num != 0 {
		row, e := readDirect(tx, id, num)
		if e != nil {
			return e
		}
		if row.Deleted {
			return nil
		}
		target = directTarget(row, id, n.Self())
	}
	removed := map[int]bool{}
	l.FirstUnread = 0
	for i := 1; i <= l.Count; i++ {
		row, e := readDirect(tx, id, i)
		if e != nil {
			return e
		}
		if row.Deleted {
			continue
		}
		c := parseChange(row.Text)
		unread := !row.Sent && row.State != "Read" && row.State != "Recalled"
		if num != 0 && i != num && !(c.hidden() && c.target == target) {
			if unread && l.FirstUnread == 0 {
				l.FirstUnread = i
			}
			continue
		}
		if unread {
			l.Unread = max(0, l.Unread-1)
		}
		removed[i] = true
		if e = erase(tx, id, directTarget(row, id, n.Self()), i); e != nil {
			return e
		}
		ref := directRef{Deleted: true, Sent: row.Sent, ID: row.ID}
		if e = tx.Put(privateKey(id, i), ref); e != nil {
			return e
		}
		if e = journal(tx, syncRef{Peer: id, Number: i}); e != nil {
			return e
		}
	}
	if e := prune(tx, "out/"+id, &l.Out, removed); e != nil {
		return e
	}
	if e := prune(tx, "reads/"+id, &l.Reads, removed); e != nil {
		return e
	}
	return tx.Put("log/"+id, l)
}

// Zero selects the complete conversation. The UI confirms destructive actions.
func (n *Client) Delete(num int) error {
	id := n.Focus()
	if n.vault == nil || id == "" {
		return ErrHistoryLocked
	}
	e := n.vault.Update(func(tx *history.Tx) error { return n.erasePrivate(tx, id, num) })
	if e == nil {
		n.revision.Add(1)
	}
	return e
}

func (r *Room) Delete(num int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || num < 0 || num > r.store.Count() {
		return ErrReplyNumber
	}
	return r.erasePosts(num)
}
func (r *Room) erasePosts(num int) error {
	target := ""
	if num > 0 {
		p, e := r.read(num - 1)
		if e != nil {
			return r.corrupt()
		}
		if p.Deleted {
			return nil
		}
		target = roomTarget(p)
	}
	// Read outside the writer transaction: Range and Lookup own their locks.
	type item struct {
		index int
		post  Post
	}
	var batch []item
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := r.store.Update(func(tx *history.Tx) error {
			for _, v := range batch {
				p := v.post
				if err := erase(tx, "room", roomTarget(p), v.index); err != nil {
					return err
				}
				if err := tx.ReplaceMessage(v.index, encoded(p)); err != nil {
					return err
				}
				if err := journal(tx, syncRef{Peer: p.Author, Version: p.Version, Seq: p.Seq, Digest: token(p)}); err != nil {
					return err
				}
			}
			return nil
		})
		batch = batch[:0]
		r.window = nil
		return err
	}
	for i := 1; i <= r.store.Count(); i++ {
		p, e := r.read(i - 1)
		if e != nil {
			return r.corrupt()
		}
		_, text := splitStamp(p.Text)
		c := parseChange(text)
		if p.Deleted || num != 0 && i != num && !(c.hidden() && c.target == target) {
			continue
		}
		p.Text = ""
		batch = append(batch, item{i, p})
		if len(batch) == 128 {
			if e := flush(); e != nil {
				return e
			}
		}
	}
	return flush()
}
