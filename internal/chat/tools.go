package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
)

func (n *Client) Preference(name string, on bool) error {
	id := n.Focus()
	if id == "" || n.vault == nil {
		return ErrHistoryLocked
	}
	e := n.vault.Update(func(tx *history.Tx) error {
		var l directLog
		if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || !l.Verified {
			return denied
		}
		switch name {
		case "pin":
			l.Pinned = on
		case "mute":
			l.Muted = on
		default:
			return denied
		}
		return tx.Put("log/"+id, l)
	})
	if e == nil {
		n.revision.Add(1)
	}
	return e
}
func (r *Room) Preference(name string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return ErrHistoryLocked
	}
	var key string
	switch name {
	case "mute":
		key = "muted"
	case "pin":
		key = "pinned"
	default:
		return denied
	}
	return r.store.Update(func(tx *history.Tx) error { return tx.Put(key, on) })
}
func (r *Room) Readers(num int) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || num < 1 || num > r.store.Count() {
		return "", ErrReplyNumber
	}
	p, err := r.read(num - 1)
	if err != nil {
		return "", r.corrupt()
	}
	if err := r.displayPost(&p, num); err != nil {
		return "", r.corrupt()
	}
	if p.Author != r.self || p.Deleted || p.Hidden || p.Recalled {
		return "", ErrReplyNumber
	}
	var a audience
	if err = r.store.View(func(tx *history.Tx) error { _, err := tx.Get(audienceKey(p.Seq), &a); return err }); err != nil {
		return "", err
	}
	var read, unread []string
	for id, state := range a {
		label := Nickname(id) + " #" + id[len(id)-8:]
		if state == 2 {
			read = append(read, label)
		} else {
			unread = append(unread, label)
		}
	}
	slices.Sort(read)
	slices.Sort(unread)
	return fmt.Sprintf("Read (%d): %s\nUnread (%d): %s", len(read), strings.Join(read, ", "), len(unread), strings.Join(unread, ", ")), nil
}
func (n *Client) Readers(num int) (string, error) {
	id := n.Focus()
	rows, err := n.directHistory(id, num, 1)
	if err != nil {
		return "", err
	}
	if len(rows) != 1 || rows[0].Number != num || !rows[0].Sent || rows[0].Recalled {
		return "", ErrReplyNumber
	}
	return fmt.Sprintf("#%d %s: %s", num, Nickname(id), rows[0].State), nil
}

func star(store *history.Store, scope string, num int, on bool) error {
	return store.Update(func(tx *history.Tx) error { return tx.Put(fmt.Sprintf("star/%s/%d", scope, num), on) })
}
func (n *Client) Star(num int, on bool) error {
	id := n.Focus()
	rows, e := n.directHistory(id, num, 1)
	if e != nil || len(rows) != 1 || rows[0].Number != num || rows[0].Recalled {
		return ErrReplyNumber
	}
	e = star(n.vault, id, num, on)
	n.revision.Add(1)
	return e
}
func (r *Room) Star(num int, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || num < 1 || num > r.store.Count() {
		return ErrReplyNumber
	}
	p, err := r.read(num - 1)
	if err != nil || r.displayPost(&p, num) != nil {
		return r.corrupt()
	}
	if p.Hidden || p.Recalled || p.Deleted {
		return ErrReplyNumber
	}
	r.window = nil
	return star(r.store, "room", num, on)
}

// Entries reads one bounded page without sending receipts.
type Entry struct {
	Number               int
	Text, Target, Thread string
	Starred, Recalled    bool
}

func (n *Client) Entries(end int) ([]Entry, error) {
	return n.EntriesFor(n.Focus(), end)
}

// EntriesFor binds an export to the contact selected at confirmation time.
func (n *Client) EntriesFor(id string, end int) ([]Entry, error) {
	rows, e := n.directHistory(id, end, 100)
	if e != nil {
		return nil, e
	}
	var list []Entry
	for _, row := range rows {
		list = append(list, Entry{row.Number, row.Text, directTarget(row, id, n.Self()), row.Thread, row.Starred, row.Recalled})
	}
	return list, nil
}
func (r *Room) Entries(end int) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.damaged || r.ctx.Err() != nil {
		return nil, ErrHistoryLocked
	}
	if end <= 0 || end > r.store.Count() {
		end = r.store.Count()
	}
	var list []Entry
	for i := max(0, end-100); i < end; i++ {
		p, e := r.read(i)
		if e != nil {
			return nil, r.corrupt()
		}
		if p.Deleted {
			continue
		}
		if e = r.displayPost(&p, i+1); e != nil {
			return nil, e
		}
		if !p.Hidden {
			list = append(list, Entry{i + 1, p.Text, roomTarget(p), p.Thread, p.Starred, p.Recalled})
		}
	}
	return list, nil
}
func (n *Client) Diagnostics() string {
	n.mu.Lock()
	id, lan, paused := n.focus, n.lan, n.wifiPausedLocked()
	online, known, dialing := len(n.sessions), len(n.known), len(n.dialing)
	radar := n.radar != nil
	n.mu.Unlock()
	s := fmt.Sprintf("LAN %t · Wi-Fi paused %t · %d/%d peers online · %d connecting", lan, paused, online, known, dialing)
	switch {
	case paused:
		s += "\nNetwork changed. Use /home then /lock before selecting Wi-Fi."
	case !lan:
		s += "\nLocal only. Select Wi-Fi for delivery."
	case radar:
		s += "\nDiscovery active · retry scan every 2s. Check subnet and client isolation."
	default:
		s += "\nManual connection. Use /addr and /connect."
	}
	if n.vault != nil && id != "" {
		var l directLog
		err := n.vault.View(func(tx *history.Tx) error { _, err := tx.Get("log/"+id, &l); return err })
		if err != nil || l.Out.Head > l.Out.Tail || l.Reads.Head > l.Reads.Tail {
			return s + "\nQueue unavailable. Check storage."
		}
		s += fmt.Sprintf("\nSelected chat · %d pending deliveries · %d pending read receipts", l.Out.Tail-l.Out.Head, l.Reads.Tail-l.Reads.Head)
		if hint := n.RelayHint(); hint != "" && n.Focus() == id {
			s += "\n" + hint
		}
	}
	return s
}
func (r *Room) Diagnostics() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return fmt.Sprintf("Discovery %t · %d peers online · roster v%d · %d records · damaged %t", r.radar != nil, len(r.peers), r.meta.List.Version, r.store.Count(), r.damaged)
}

func (r *Room) Resume(pass []byte) bool { return r.ctx.Err() == nil && r.store.CheckPass(pass) }
