package chat

import "github.com/9theresa9/ChatCli/internal/history"

// Unread posts are linked by immutable author/signature targets. New posts,
// out-of-order reads, recalls and deletion each touch at most two neighbours.
// The index starts with new arrivals, without replaying old room archives.
type roomUnread struct {
	First, Last string
	Count       int
}

type unreadPost struct {
	Number        int
	Before, After string
}

const unreadKey = "room/unread"

func loadUnread(tx *history.Tx, target string) (unreadPost, error) {
	var item unreadPost
	if ok, err := tx.Get(unreadKey+"/"+target, &item); err != nil || !ok || item.Number < 1 {
		return unreadPost{}, history.ErrLocked
	}
	return item, nil
}

func appendUnread(tx *history.Tx, target string, number int) error {
	var list roomUnread
	if _, err := tx.Get(unreadKey, &list); err != nil {
		return err
	}
	if list.Last == "" {
		list.First = target
	} else {
		prev, err := loadUnread(tx, list.Last)
		if err != nil {
			return err
		}
		prev.After = target
		if err := tx.Put(unreadKey+"/"+list.Last, prev); err != nil {
			return err
		}
	}
	if err := tx.Put(unreadKey+"/"+target, unreadPost{Number: number, Before: list.Last}); err != nil {
		return err
	}
	list.Last = target
	list.Count++
	return tx.Put(unreadKey, list)
}

func dropUnread(tx *history.Tx, target string) error {
	var item unreadPost
	if ok, err := tx.Get(unreadKey+"/"+target, &item); err != nil || !ok {
		return err
	}
	var list roomUnread
	if _, err := tx.Get(unreadKey, &list); err != nil || list.Count < 1 {
		return history.ErrLocked
	}
	if item.Before == "" {
		list.First = item.After
	} else {
		prev, err := loadUnread(tx, item.Before)
		if err != nil {
			return err
		}
		prev.After = item.After
		if err := tx.Put(unreadKey+"/"+item.Before, prev); err != nil {
			return err
		}
	}
	if item.After == "" {
		list.Last = item.Before
	} else {
		next, err := loadUnread(tx, item.After)
		if err != nil {
			return err
		}
		next.Before = item.Before
		if err := tx.Put(unreadKey+"/"+item.After, next); err != nil {
			return err
		}
	}
	if err := tx.Remove(unreadKey + "/" + target); err != nil {
		return err
	}
	list.Count--
	return tx.Put(unreadKey, list)
}

// Summary returns a bounded, display-only snapshot. Reading a preview never
// marks a post read or schedules expiry.
func (r *Room) Summary() (Conversation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return Conversation{}, ErrHistoryLocked
	}
	c := Conversation{ID: r.meta.List.Group, Name: r.meta.List.Name}
	if err := r.store.View(func(tx *history.Tx) error {
		if _, err := tx.Get("pinned", &c.Pinned); err != nil {
			return err
		}
		if _, err := tx.Get("muted", &c.Muted); err != nil {
			return err
		}
		var list roomUnread
		if _, err := tx.Get(unreadKey, &list); err != nil {
			return err
		}
		if list.Count > 0 {
			first, err := loadUnread(tx, list.First)
			if err != nil {
				return err
			}
			c.FirstUnread, c.Unread = first.Number, list.Count
		}
		return nil
	}); err != nil {
		return Conversation{}, r.corrupt()
	}
	count := r.store.Count()
	for i := count; i > max(0, count-16); i-- {
		p, err := r.read(i - 1)
		if err != nil {
			return Conversation{}, r.corrupt()
		}
		if err := r.displayPost(&p, i); err != nil {
			return Conversation{}, r.corrupt()
		}
		if !p.Deleted && !p.Hidden {
			c.Preview, c.Updated = snippet(p.Text, 42), p.At
			break
		}
	}
	return c, nil
}
