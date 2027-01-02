package chat

import (
	"context"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Auto-delete is a local reading policy. A remote author cannot arm it.
type expiry struct {
	Scope  string
	Number int
	At     int64
}

func schedule(tx *history.Tx, scope string, num int) error {
	// A frame acknowledges visible rows from newest to oldest. Preserve
	// the furthest actually read position, irrespective of that order.
	key := "lastread/" + scope
	var last int
	if _, err := tx.Get(key, &last); err != nil {
		return err
	}
	if num > last {
		if err := tx.Put(key, num); err != nil {
			return err
		}
	}
	var seconds int
	if _, e := tx.Get("burn/"+scope, &seconds); e != nil || seconds == 0 {
		return e
	}
	var list []expiry
	if _, e := tx.Get("expirations", &list); e != nil {
		return e
	}
	list = append(list, expiry{scope, num, time.Now().Unix() + int64(seconds)})
	return tx.Put("expirations", list)
}
func burn(store *history.Store, scope string, seconds int) error {
	if store == nil || scope == "" || seconds < 0 || seconds > 86400 {
		return denied
	}
	return store.Update(func(tx *history.Tx) error { return tx.Put("burn/"+scope, seconds) })
}
func (n *Client) Burn(seconds int) error { return burn(n.vault, n.Focus(), seconds) }
func (r *Room) Burn(seconds int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return ErrHistoryLocked
	}
	return burn(r.store, "room", seconds)
}

func expire(store *history.Store, now time.Time, remove func(expiry) error) error {
	var list []expiry
	if e := store.View(func(tx *history.Tx) error { _, e := tx.Get("expirations", &list); return e }); e != nil {
		return e
	}
	due := map[expiry]bool{}
	for _, item := range list {
		if now.Unix() >= item.At {
			if e := remove(item); e != nil {
				return e
			}
			due[item] = true
		}
	}
	if len(due) == 0 {
		return nil
	}
	return store.Update(func(tx *history.Tx) error {
		if _, e := tx.Get("expirations", &list); e != nil {
			return e
		}
		keep := list[:0]
		for _, item := range list {
			if !due[item] {
				keep = append(keep, item)
			}
		}
		return tx.Put("expirations", keep)
	})
}
func sweepRead(ctx context.Context, store *history.Store, remove func(expiry) error, failed func()) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if expire(store, now, remove) != nil {
				failed()
				return
			}
		}
	}
}
func (n *Client) expireRead(item expiry) error {
	e := n.vault.Update(func(tx *history.Tx) error { return n.erasePrivate(tx, item.Scope, item.Number) })
	if e == nil {
		n.revision.Add(1)
	}
	return e
}
func (r *Room) expireRead(item expiry) error { return r.Delete(item.Number) }
