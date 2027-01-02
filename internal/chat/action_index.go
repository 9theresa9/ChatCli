package chat

import (
	"fmt"

	"github.com/9theresa9/ChatCli/internal/history"
)

// The encrypted reverse index holds positions, never message text. Each
// hidden action points to the previous action for the same immutable target.
// A thread reply is an independent message and must survive parent deletion.
func indexAction(tx *history.Tx, scope string, number int, c change) error {
	if !c.hidden() {
		return nil
	}
	key := "action-head/" + scope + "/" + c.target
	var prev int
	if ok, err := tx.Get(key, &prev); err != nil {
		return err
	} else if ok {
		if prev < 1 || prev >= number {
			return history.ErrLocked
		}
		if err := tx.Put(fmt.Sprintf("action-prev/%s/%d", scope, number), prev); err != nil {
			return err
		}
	}
	return tx.Put(key, number)
}

// A gap means an older client wrote unindexed rows. Leave the watermark
// unchanged and fill the gap once, on the next single-message deletion.
func appendAction(tx *history.Tx, scope string, number int, c change) error {
	var through int
	if _, err := tx.Get("action-through/"+scope, &through); err != nil || through != number-1 {
		return err
	}
	if err := indexAction(tx, scope, number, c); err != nil {
		return err
	}
	return tx.Put("action-through/"+scope, number)
}

// Resolve children before the parent, so a partially completed room deletion
// can resume through the same target. Strictly decreasing links bound traversal.
func deletionPositions(tx *history.Tx, scope, target string, num, count int) ([]int, error) {
	var positions []int
	key := "action-head/" + scope + "/" + target
	limit := count
	for {
		var pos int
		ok, err := tx.Get(key, &pos)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if pos < 1 || pos > limit {
			return nil, history.ErrLocked
		}
		// A malformed self-referencing change is still deletable.
		if pos != num {
			positions = append(positions, pos)
		}
		limit = pos - 1
		key = fmt.Sprintf("action-prev/%s/%d", scope, pos)
	}
	return append(positions, num), nil
}

func privateActions(tx *history.Tx, id string, count int) error {
	key := "action-through/" + id
	var through int
	if _, err := tx.Get(key, &through); err != nil || through < 0 || through > count {
		return history.ErrLocked
	}
	if through == count {
		return nil
	}
	for i := through + 1; i <= count; i++ {
		row, err := readDirect(tx, id, i)
		if err != nil {
			return err
		}
		if err := indexAction(tx, id, i, parseChange(row.Text)); err != nil {
			return err
		}
	}
	return tx.Put(key, count)
}

// The room lock serializes appends. Read and authenticate old posts outside
// the writer transaction, then publish each batch and watermark atomically.
func (r *Room) roomActions(count int) error {
	const key = "action-through/room"
	var through int
	if err := r.store.View(func(tx *history.Tx) error { _, err := tx.Get(key, &through); return err }); err != nil || through < 0 || through > count {
		return history.ErrLocked
	}
	for through < count {
		var batch [128]change
		size := min(len(batch), count-through)
		for i := range size {
			p, err := r.read(through + i)
			if err != nil {
				return r.corrupt()
			}
			_, text := splitStamp(p.Text)
			c := parseChange(text)
			if c.hidden() {
				batch[i] = change{kind: c.kind, target: c.target}
			}
		}
		if err := r.store.Update(func(tx *history.Tx) error {
			for i, c := range batch[:size] {
				if err := indexAction(tx, "room", through+i+1, c); err != nil {
					return err
				}
			}
			return tx.Put(key, through+size)
		}); err != nil {
			return err
		}
		through += size
	}
	return nil
}
