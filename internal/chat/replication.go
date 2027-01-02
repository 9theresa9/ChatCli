package chat

import (
	"slices"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
)

// Keep only stable IDs and upload progress with the encrypted consent.
// The original archive remains the single source of text and file bytes.
// Bits follow the two sorted helper IDs. Once Done, bits denote copies
// still needing removal, never permission to upload.
type replica struct {
	Kind, ID string
	Copies   uint8
	Done     bool
	Expiry   int64
}

const bothHelpers = 3

func (x exchange) copyFor(kind, id string) replica {
	for _, r := range x.Copies {
		if r.Kind == kind && r.ID == id && r.Expiry > time.Now().Unix() {
			return r
		}
	}
	return replica{Kind: kind, ID: id}
}

func (x exchange) received(kind, id string) error {
	r := x.copyFor(kind, id)
	if r.Copies == 0 || r.Done {
		return nil
	}
	r.Done = true
	return x.saveCopy(r)
}

// A cancelled round must not restore old keys or overwrite a new grant.
// Each update publishes an immutable slice to the serial poller only after
// the transaction commits. Never mutate the UI's outstanding snapshot.
func (x exchange) saveCopy(r replica) error {
	now := time.Now().Unix()
	next := slices.DeleteFunc(slices.Clone(x.Copies), func(p replica) bool { return p.Expiry <= now })
	i := slices.IndexFunc(next, func(p replica) bool { return p.Kind == r.Kind && p.ID == r.ID })
	if r.Copies == 0 || r.Expiry <= now || r.Copies == bothHelpers && r.Kind != "text" && r.Kind != "file" {
		if i >= 0 {
			next = slices.Delete(next, i, i+1)
		}
	} else if i >= 0 {
		next[i] = r
	} else {
		// Two 128-item data queues plus the corresponding receipts. When
		// one helper is absent for days, prefer new data to old retries.
		if len(next) >= 512 {
			old := slices.IndexFunc(next, func(p replica) bool { return p.Done || p.Kind != "text" && p.Kind != "file" })
			if old < 0 {
				return mailbox.ErrFull
			}
			next = slices.Delete(next, old, old+1)
		}
		next = append(next, r)
	}
	err := x.vault.Update(func(tx *history.Tx) error {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		var c consent
		if ok, err := tx.Get(relayKey+x.peer, &c); err != nil {
			return err
		} else if !ok || c.Keys.Public != x.Keys.Public || c.Helper != x.Helper || c.Second != x.Second {
			return denied
		}
		c.Copies = next
		return tx.Put(relayKey+x.peer, c)
	})
	if err == nil {
		x.Copies = next
	}
	return err
}

// Recheck the exact queue entry before filling a gap. A direct delivery,
// deletion or cancelled attachment can have overtaken the missing helper.
func (x exchange) replicaText(id string) (*directMessage, error) {
	var m *directMessage
	err := x.vault.View(func(tx *history.Tx) error {
		var pos int
		if ok, e := tx.Get("sent/"+x.peer+"/"+id, &pos); e != nil || !ok || pos <= x.First {
			return e
		}
		row, e := readDirect(tx, x.peer, pos)
		if e != nil {
			return e
		}
		if !row.Deleted && row.Sent && row.ID == id && (row.State == "Queued" || row.State == "Pending") {
			m = &row.directMessage
		}
		return nil
	})
	return m, err
}

// Inspect only local queue metadata for already uploaded copies. Do not
// read attachment bytes or hold a database transaction across network I/O.
func (x exchange) retireFinished() error {
	var finished []replica
	for _, r := range x.Copies {
		if r.Kind == "file" && !r.Done && !x.files.MailPending(r.ID) {
			finished = append(finished, r)
		}
	}
	err := x.vault.View(func(tx *history.Tx) error {
		for _, r := range x.Copies {
			if r.Kind != "text" || r.Done || r.Expiry <= time.Now().Unix() {
				continue
			}
			var pos int
			if ok, e := tx.Get("sent/"+x.peer+"/"+r.ID, &pos); e != nil || !ok {
				return history.ErrLocked
			}
			var ref directRef
			if ok, e := tx.Get(privateKey(x.peer, pos), &ref); e != nil || !ok || !ref.Sent {
				return history.ErrLocked
			}
			if ref.Deleted || ref.State == "Delivered" || ref.State == "Read" {
				finished = append(finished, r)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, r := range finished {
		if err := x.received(r.Kind, r.ID); err != nil {
			return err
		}
	}
	return nil
}

func (x exchange) syncCopies(online bool) error {
	if len(x.Copies) == 0 {
		return nil
	}
	if err := x.retireFinished(); err != nil {
		return err
	}
	var issue error
	work := 0
	// Withdraw first. A full helper cannot accept uploads until some
	// delivered copies have been removed, even if they were queued last.
	for _, cleanup := range []bool{true, false} {
		for _, r := range x.Copies {
			if r.Done != cleanup {
				continue
			}
			if work == 8 || x.ctx.Err() != nil {
				break
			}
			if r.Expiry <= time.Now().Unix() {
				continue
			}
			here := r.Copies&x.slot != 0
			if r.Done && !here || !r.Done && here {
				continue
			}
			if !r.Done && (r.Kind == "text" || r.Kind == "file") && (!x.Ready || online) {
				continue
			}
			work++
			if err := x.syncCopy(r); err != nil {
				issue = err
			}
		}
	}
	return issue
}
func (x exchange) syncCopy(r replica) error {
	l := letter{Kind: r.Kind, ID: r.ID}
	if r.Done {
		if _, err := x.link.Do(x.ctx, x.peer, "withdraw", mailbox.Item{ID: l.tag(x.Keys.Remote)}); err != nil {
			return err
		}
		r.Copies &^= x.slot
		return x.saveCopy(r)
	}
	var data []byte
	switch r.Kind {
	case "text":
		m, err := x.replicaText(r.ID)
		if err != nil {
			return err
		}
		if m == nil {
			return x.received(r.Kind, r.ID)
		}
		l.Text = m
	case "file":
		p, b, err := x.files.MailReplica(x.Files, r.ID)
		if err != nil {
			return err
		}
		if p.ID == "" {
			return x.received(r.Kind, r.ID)
		}
		if b == nil {
			return nil
		}
		defer clear(b)
		defer x.files.EndUpload(p.ID)
		l.File, data = &p, b
	}
	_, err := x.send(l, data)
	return err
}
