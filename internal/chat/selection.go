package chat

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
)

// Selection binds a short-lived confirmation to the precise displayed
// version of each message. The terminal retains no preview text here.
type Selection struct {
	session                  <-chan struct{}
	self, scope, destination string
	version                  uint64
	deadline                 time.Time
	rows                     []selectedRow
}

type selectedRow struct {
	number int
	digest [32]byte
}

var errSelection = errors.New("Selection changed or expired. Preview again.")

func selected(number int, target, text string) selectedRow {
	return selectedRow{number, sha256.Sum256([]byte(target + "\x00" + text))}
}

func (s *Selection) Numbers() string {
	var labels []string
	for _, r := range s.rows {
		labels = append(labels, strconv.Itoa(r.number))
	}
	return strings.Join(labels, ", ")
}

func selectionWindow(first, last, count int, day string) (int, int, error) {
	if first == 0 && last == 0 && day != "" {
		first, last = max(1, count-99), count
	}
	if first <= 0 || last < first || last > count || last-first >= 100 {
		return 0, 0, ErrReplyNumber
	}
	if day != "" {
		if _, e := time.Parse(time.DateOnly, day); e != nil {
			return 0, 0, errors.New("Use on:YYYY-MM-DD.")
		}
	}
	return first, last, nil
}
func (s *Selection) include(day string, at int64, row selectedRow) {
	if day == "" || at > 0 && time.UnixMilli(at).Format(time.DateOnly) == day {
		s.rows = append(s.rows, row)
	}
}

func (n *Client) selectedRow(tx *history.Tx, id string, num int) (DirectRow, error) {
	row, e := readDirect(tx, id, num)
	if e == nil {
		e = n.displayDirect(tx, id, &row)
	}
	return row, e
}

func (n *Client) SelectMessages(first, last int, day string) (*Selection, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || n.ctx.Err() != nil || !n.known[n.focus] {
		return nil, ErrHistoryLocked
	}
	s := &Selection{session: n.ctx.Done(), self: n.Self(), scope: n.focus, version: n.focusVersion, deadline: time.Now().Add(time.Minute)}
	err := n.vault.View(func(tx *history.Tx) error {
		var l directLog
		if ok, e := tx.Get("log/"+s.scope, &l); e != nil || !ok || !l.Verified {
			return ErrHistoryLocked
		}
		start, end, e := selectionWindow(first, last, l.Count, day)
		if e != nil {
			return e
		}
		for i := start; i <= end; i++ {
			r, e := n.selectedRow(tx, s.scope, i)
			if e != nil {
				return e
			}
			if !r.Deleted && !r.Hidden {
				s.include(day, r.At, selected(i, directTarget(r, s.scope, s.self), r.Text))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(s.rows) == 0 {
		return nil, ErrReplyNumber
	}
	return s, nil
}

func (n *Client) currentSelection(s *Selection) bool {
	return s != nil && s.session == n.ctx.Done() && len(s.rows) > 0 && n.vault != nil && n.ctx.Err() == nil && time.Now().Before(s.deadline) &&
		s.scope == n.focus && s.version == n.focusVersion && s.self == n.Self() && n.known[s.scope]
}

func (n *Client) DeleteSelection(s *Selection) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.currentSelection(s) || s.destination != "" {
		return errSelection
	}
	err := n.vault.Update(func(tx *history.Tx) error {
		for _, row := range s.rows {
			r, e := n.selectedRow(tx, s.scope, row.number)
			if e != nil {
				return e
			}
			if r.Deleted || r.Hidden || selected(r.Number, directTarget(r, s.scope, s.self), r.Text) != row {
				return errSelection
			}
			if e = n.erasePrivate(tx, s.scope, row.number); e != nil {
				return e
			}
		}
		return nil
	})
	if err == nil {
		n.revision.Add(1)
	}
	return err
}

// Forward requires a separate preview. Prefix the body so copied text
// cannot become a command or an authenticated edit on the destination.
func (n *Client) Forward(num int, destination string, confirm *Selection) (*Selection, string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctx.Err() != nil || n.vault == nil || !n.known[n.focus] || !n.known[destination] || destination == n.focus || num <= 0 {
		return nil, "", errors.New("Choose a message and a different verified contact by full ID.")
	}
	rows, err := n.directHistory(n.focus, num, 1)
	if err != nil {
		return nil, "", err
	}
	if len(rows) != 1 || rows[0].Number != num || rows[0].Recalled {
		return nil, "", ErrReplyNumber
	}
	row := rows[0]
	mark := selected(num, directTarget(row, n.focus, n.Self()), row.Text)
	body := "[forwarded] " + row.Text
	if len(body) > network.MaxText {
		return nil, "", errors.New("Message too long to forward.")
	}
	if confirm == nil {
		s := &Selection{session: n.ctx.Done(), self: n.Self(), scope: n.focus, version: n.focusVersion, destination: destination, deadline: time.Now().Add(time.Minute), rows: []selectedRow{mark}}
		return s, body, nil
	}
	if !n.currentSelection(confirm) || confirm.destination != destination || confirm.rows[0] != mark {
		return nil, "", errSelection
	}
	confirm.deadline = time.Time{}
	_, err = n.persist(destination, directMessage{ID: randomID(), Text: body, At: time.Now().UnixMilli(), Name: n.name, Color: mailColor(n.Snapshot().Color)}, true, true)
	return nil, "", err
}

func (r *Room) SelectMessages(first, last int, day string) (*Selection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || r.meta.List.Group == "" {
		return nil, ErrHistoryLocked
	}
	start, end, e := selectionWindow(first, last, r.store.Count(), day)
	if e != nil {
		return nil, e
	}
	s := &Selection{session: r.ctx.Done(), self: r.self, scope: r.meta.List.Group, deadline: time.Now().Add(time.Minute)}
	for i := start; i <= end; i++ {
		p, e := r.read(i - 1)
		if e != nil || r.displayPost(&p, i) != nil {
			return nil, r.corrupt()
		}
		if !p.Deleted && !p.Hidden {
			s.include(day, p.At, selected(i, roomTarget(p), p.Text))
		}
	}
	if len(s.rows) == 0 {
		return nil, ErrReplyNumber
	}
	return s, nil
}
func (r *Room) DeleteSelection(s *Selection) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s == nil || s.session != r.ctx.Done() || r.ctx.Err() != nil || r.damaged || s.self != r.self || s.scope != r.meta.List.Group || !time.Now().Before(s.deadline) {
		return errSelection
	}
	for _, mark := range s.rows {
		p, e := r.read(mark.number - 1)
		if e != nil || r.displayPost(&p, mark.number) != nil {
			return r.corrupt()
		}
		if p.Deleted || p.Hidden || selected(mark.number, roomTarget(p), p.Text) != mark {
			return errSelection
		}
	}
	for i, mark := range s.rows {
		if e := r.erasePosts(mark.number); e != nil {
			return fmt.Errorf("Stopped after %d deletions: %w", i, e)
		}
	}
	return nil
}

func lastRead(store *history.Store, scope string) (int, error) {
	var num int
	err := store.View(func(tx *history.Tx) error { _, e := tx.Get("lastread/"+scope, &num); return e })
	if err == nil && num == 0 {
		return 0, errors.New("No saved read position yet.")
	}
	return num, err
}
func (n *Client) LastRead() (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || n.ctx.Err() != nil || !n.known[n.focus] {
		return 0, ErrHistoryLocked
	}
	return lastRead(n.vault, n.focus)
}
func (r *Room) LastRead() (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return 0, ErrHistoryLocked
	}
	return lastRead(r.store, "room")
}
