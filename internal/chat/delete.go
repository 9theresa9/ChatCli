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
	// A head deletion can advance the cursor without rewriting any later
	// entries. Keep compacting the tail only for gaps inside the queue.
	for q.Head < q.Tail && len(removed) > 0 {
		pos, err := q.front(tx, key)
		if err != nil {
			return err
		}
		if !removed[pos] {
			break
		}
		if err := q.pop(tx, key); err != nil {
			return err
		}
		delete(removed, pos)
	}
	if len(removed) == 0 {
		return nil
	}
	old := *q
	q.Tail = q.Head
	for ; old.Head < old.Tail; old.Head++ {
		pos, err := old.front(tx, key)
		if err != nil {
			return err
		}
		if !removed[pos] && old.Head == q.Tail {
			q.Tail++
			continue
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
	var positions []int
	count := l.Count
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
		if e = privateActions(tx, id, l.Count); e != nil {
			return e
		}
		positions, e = deletionPositions(tx, id, target, num, l.Count)
		if e != nil {
			return e
		}
		count = len(positions)
	}
	out, reads := map[int]bool{}, map[int]bool{}
	for j := range count {
		i := j + 1
		if num != 0 {
			i = positions[j]
		}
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
			return history.ErrLocked
		}
		if row.Sent {
			out[i] = true
		} else if row.State == "Read" && !c.hidden() {
			reads[i] = true
		}
		if e = erase(tx, id, directTarget(row, id, n.Self()), i); e != nil {
			return e
		}
		ref := directRef{Deleted: true, Sent: row.Sent, ID: row.ID}
		if unread && num != 0 {
			e = consumeUnread(tx, id, &l, i, ref)
		} else {
			e = tx.Put(privateKey(id, i), ref)
		}
		if e != nil {
			return e
		}
		if e = journal(tx, syncRef{Peer: id, Number: i}); e != nil {
			return e
		}
	}
	if num == 0 {
		l.FirstUnread, l.Unread = 0, 0
	}
	if e := prune(tx, "out/"+id, &l.Out, out); e != nil {
		return e
	}
	if e := prune(tx, "reads/"+id, &l.Reads, reads); e != nil {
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
	count := r.store.Count()
	var positions []int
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
		if err := r.roomActions(count); err != nil {
			return err
		}
		if err := r.store.View(func(tx *history.Tx) error {
			positions, e = deletionPositions(tx, "room", target, num, count)
			return e
		}); err != nil {
			return err
		}
		count = len(positions)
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
	for j := range count {
		i := j + 1
		if num != 0 {
			i = positions[j]
		}
		p, e := r.read(i - 1)
		if e != nil {
			return r.corrupt()
		}
		_, text := splitStamp(p.Text)
		c := parseChange(text)
		if p.Deleted {
			continue
		}
		if num != 0 && i != num && !(c.hidden() && c.target == target) {
			return r.corrupt()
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
