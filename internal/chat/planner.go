package chat

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

const planKey = "local/plans"
const maxPlans = 64

type plan struct {
	ID     uint64
	Peer   string
	Due    int64
	Number int
	Ready  bool
}
type plans struct {
	Next  uint64
	Items []plan
}

func (p plan) key() string { return fmt.Sprintf("%s/%d", planKey, p.ID) }

func forgetSchedule(tx *history.Tx, peer string) error {
	var q plans
	if ok, e := tx.Get(planKey, &q); !ok || e != nil {
		return e
	}
	for _, p := range q.Items {
		if p.Peer == peer && p.Number == 0 {
			if e := tx.Remove(p.key()); e != nil {
				return e
			}
		}
	}
	q.Items = slices.DeleteFunc(q.Items, func(p plan) bool { return p.Peer == peer })
	return tx.Put(planKey, q)
}

func (n *Client) reminderTarget(tx *history.Tx, id string, num int) (bool, error) {
	row, err := readDirect(tx, id, num)
	if err != nil {
		return false, err
	}
	if err = n.displayDirect(tx, id, &row); err != nil {
		return false, err
	}
	return !row.Deleted && !row.Hidden && !row.Recalled, nil
}

// Plan queues a send (number zero) or a local reminder. Persist a stable
// outgoing identity now so a crash after enqueue cannot duplicate a send.
func (n *Client) Plan(id string, due time.Time, text string, number int) (uint64, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || n.ctx.Err() != nil || n.focus != id || !n.known[id] {
		return 0, ErrHistoryLocked
	}
	now := time.Now()
	if due.UnixMilli() <= now.UnixMilli() || due.After(now.Add(365*24*time.Hour)) {
		return 0, errors.New("Choose a future time within one year.")
	}
	if number < 0 || number > 0 && text != "" || number == 0 && (!textsafe.Printable(text, network.MaxText) || strings.TrimSpace(text) == "" || strings.HasPrefix(strings.TrimSpace(text), "/") || parseChange(text).kind != "") {
		return 0, errors.New("Schedule a plain text message or choose a reminder number.")
	}
	p := plan{Peer: id, Due: due.UnixMilli(), Number: number}
	color := mailColor(n.Snapshot().Color)
	err := n.vault.Update(func(tx *history.Tx) error {
		var l directLog
		if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || !l.Verified {
			return ErrHistoryLocked
		}
		if number > 0 {
			if number > l.Count {
				return ErrReplyNumber
			}
			if valid, e := n.reminderTarget(tx, id, number); e != nil {
				return e
			} else if !valid {
				return ErrReplyNumber
			}
		}
		var q plans
		if _, e := tx.Get(planKey, &q); e != nil {
			return e
		}
		if len(q.Items) >= maxPlans {
			return errors.New("Schedule full. Cancel an item first.")
		}
		for _, old := range q.Items {
			if old.Peer != id || old.Number != number || old.Due/1000 != p.Due/1000 {
				continue
			}
			var saved directMessage
			if number == 0 {
				if ok, e := tx.Get(old.key(), &saved); e != nil || !ok {
					return history.ErrLocked
				}
				if saved.Text != text {
					continue
				}
			}
			return errors.New("Already scheduled.")
		}
		q.Next++
		p.ID = q.Next
		if number == 0 {
			m := directMessage{ID: randomID(), At: p.Due, Text: text, Color: color, Name: n.name}
			if !validMail(m) {
				return ErrHistoryLocked
			}
			if err := tx.Put(p.key(), m); err != nil {
				return err
			}
		}
		q.Items = append(q.Items, p)
		// When unlocking after several deadlines, deliver in scheduled order.
		slices.SortStableFunc(q.Items, func(a, b plan) int { return cmp.Compare(a.Due, b.Due) })
		return tx.Put(planKey, q)
	})
	if err != nil {
		return 0, err
	}
	select {
	case n.planWake <- struct{}{}:
	default:
	}
	return p.ID, nil
}

// Agenda lists this contact's items without disclosing message bodies.
// A nonzero cancellation number is scoped to the contact and item kind.
func (n *Client) Agenda(id string, reminders bool, cancel uint64) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || n.ctx.Err() != nil || n.focus != id || !n.known[id] {
		return "", ErrHistoryLocked
	}
	var lines []string
	run := n.vault.View
	if cancel != 0 {
		run = n.vault.Update
	}
	err := run(func(tx *history.Tx) error {
		var q plans
		if _, e := tx.Get(planKey, &q); e != nil {
			return e
		}
		for i, p := range q.Items {
			if p.Peer != id || (p.Number != 0) != reminders {
				continue
			}
			if cancel != 0 {
				if cancel != p.ID {
					continue
				}
				if p.Number == 0 {
					if err := tx.Remove(p.key()); err != nil {
						return err
					}
				}
				q.Items = slices.Delete(q.Items, i, i+1)
				return tx.Put(planKey, q)
			}
			status := "send"
			if reminders {
				status = fmt.Sprintf("remind #%d", p.Number)
				if p.Ready {
					status += " (due)"
				}
			}
			lines = append(lines, fmt.Sprintf("%d · %s · %s", p.ID, time.UnixMilli(p.Due).Format(time.RFC3339), status))
		}
		if cancel != 0 {
			return errors.New("No such scheduled item in this chat.")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if cancel != 0 {
		return "Scheduled item removed.", nil
	}
	if len(lines) == 0 {
		return "No scheduled items in this chat.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// Sleep until a new task or the next deadline. With pending work only,
// recheck the wall clock at least once per minute after suspend or a clock change.
func (n *Client) runSchedule() {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	failed := false
	for n.ctx.Err() == nil {
		next, err := n.runDue(time.Now())
		if err != nil {
			if !failed {
				n.planNotice("Schedule delayed. Check local storage.")
			}
			next = time.Now().Add(5 * time.Second)
		}
		failed = err != nil
		var alarm <-chan time.Time
		if !next.IsZero() {
			timer.Reset(min(time.Minute, time.Until(next)))
			alarm = timer.C
		} else {
			timer.Stop()
		}
		select {
		case <-n.ctx.Done():
			return
		case <-n.planWake:
		case <-alarm:
		}
	}
}
func (n *Client) planNotice(text string) {
	select {
	case n.events <- Event{Kind: Notice, Text: text}:
	default:
	}
}

func (n *Client) runDue(now time.Time) (time.Time, error) {
	var next time.Time
	var q plans
	if err := n.vault.View(func(tx *history.Tx) error { _, err := tx.Get(planKey, &q); return err }); err != nil {
		return next, err
	}
	var issue error
	for _, p := range q.Items {
		if n.ctx.Err() != nil {
			return next, n.ctx.Err()
		}
		if p.Ready {
			continue
		}
		due := time.UnixMilli(p.Due)
		if due.After(now) {
			if next.IsZero() || due.Before(next) {
				next = due
			}
		} else {
			if err := n.firePlan(p); err != nil {
				issue = err
			}
		}
	}
	return next, issue
}

// Cancellation, forgetting a contact, shutdown and queue admission all
// serialize on the client lock. Read the plan again after taking it.
func (n *Client) firePlan(p plan) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctx.Err() != nil || !n.known[p.Peer] {
		return nil
	}
	var q plans
	var m directMessage
	index := -1
	notify := false
	err := n.vault.View(func(tx *history.Tx) error {
		if _, e := tx.Get(planKey, &q); e != nil {
			return e
		}
		index = slices.Index(q.Items, p)
		if index < 0 {
			return nil
		}
		if p.Number > 0 {
			var e error
			notify, e = n.reminderTarget(tx, p.Peer, p.Number)
			return e
		}
		if ok, e := tx.Get(p.key(), &m); e != nil || !ok || !validMail(m) || m.At != p.Due {
			return history.ErrLocked
		}
		return nil
	})
	if err != nil || index < 0 {
		return err
	}
	if p.Number == 0 {
		if _, err = n.persist(p.Peer, m, true, true); err != nil {
			return err
		}
	}
	if notify {
		q.Items[index].Ready = true
	} else {
		q.Items = slices.Delete(q.Items, index, index+1)
	}
	err = n.vault.Update(func(tx *history.Tx) error {
		if p.Number == 0 {
			if e := tx.Remove(p.key()); e != nil {
				return e
			}
		}
		return tx.Put(planKey, q)
	})
	if err == nil && notify {
		n.planNotice("Reminder due. Check /remind list in your chat.")
	}
	return err
}
