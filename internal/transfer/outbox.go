package transfer

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// The head retains the original on-disk fields. The bounded tail contains
// encrypted archive references, never paths to the sender's source files.
const queueLimit = 16

type queuedFile struct {
	Offer           Packet
	Number          int
	Created, Hosted int64
}

type outbox struct {
	queuedFile
	Waiting []queuedFile `json:",omitempty"`
}

func (q queuedFile) job() *job {
	return &job{offer: q.Offer, number: q.Number, created: q.Created, hosted: q.Hosted, confirmed: true, peers: make(map[*Link]*stream)}
}
func (j *job) queued() queuedFile {
	return queuedFile{j.offer, j.number, j.created, j.hosted}
}

func (h *Hub) durable() bool { return h.vault != nil && !h.group && h.scope != "" }

// The outgoing slot survives an incoming invitation. Caller holds h.mu.
func (h *Hub) outgoing() *job {
	if j := h.active; j != nil && j.incoming {
		return j.parked
	}
	return h.active
}

func (h *Hub) setOutgoing(j *job) {
	if h.active != nil && h.active.incoming {
		h.active.parked = j
	} else {
		h.active = j
	}
}

func (h *Hub) restore() error {
	if !h.durable() {
		return nil
	}
	var q outbox
	return h.vault.View(func(tx *history.Tx) error {
		ok, e := tx.Get("offer/"+h.scope, &q)
		if !ok || e != nil {
			return e
		}
		if len(q.Waiting) >= queueLimit {
			return history.ErrLocked
		}
		last := 0
		for _, item := range append([]queuedFile{q.queuedFile}, q.Waiting...) {
			if !validOffer(item.Offer) && !validLarge(item.Offer) || item.Number <= last {
				return history.ErrLocked
			}
			last = item.Number
			// Older builds queued undecodable pictures as ordinary files.
			// Keep the archive intact, but never invite for those entries.
			if pictureFormat(item.Offer.Name) != "" {
				info, err := tx.Info(h.scope, item.Number)
				if err != nil || !info.Sent || info.Name != item.Offer.Name || info.Size != item.Offer.Size {
					return history.ErrLocked
				}
				if !strings.Contains(info.Ref.Path, "/Pictures/") {
					h.note = "Image rejected. Old queue entry was not a validated picture. Choose a valid image."
					return nil
				}
			}
		}
		h.active, h.waiting = q.job(), q.Waiting
		return nil
	})
}

func (j *job) hostedAt(now time.Time) bool { return j.hosted > now.Unix() }

func (j *job) stageOffer(l *Link, s *stream, now time.Time) {
	s.phase, s.last = phaseWaiting, now
	if j.offer.Size > Limit {
		s.phase = phaseLimit
		l.control = &Packet{ID: j.offer.ID, Op: "limits"}
		return
	}
	p := j.offer
	p.Resume = l.h.durable()
	l.control = &p
}

// Only a durable private job can invite a link outside the original peer set.
func (h *Hub) invite(l *Link, now time.Time) {
	j := h.active
	if !h.durable() || j == nil || j.incoming || j.clearFailed || j.uploading || j.hostedAt(now) || j.peers[l] != nil || l.control != nil {
		return
	}
	s := &stream{last: now}
	j.peers[l] = s
	if j.confirmed {
		j.stageOffer(l, s, now)
	}
}
func (h *Hub) load(j *job) bool {
	if j.data != nil {
		return true
	}
	if !h.durable() && !(h.group && j.offer.Broadcast) {
		return false
	}
	return h.vault.View(func(tx *history.Tx) error {
		info, data, e := tx.File(h.scope, j.number)
		if e != nil || !info.Sent || info.Name != j.offer.Name || len(data) != j.offer.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != j.offer.Digest {
			return history.ErrLocked
		}
		j.data = data
		return nil
	}) == nil
}

// Advance the durable head and the parked or active job together. A failed
// deletion must not make a terminal offer eligible for retry.
func (h *Hub) advance(j *job) error {
	err := h.vault.Update(func(tx *history.Tx) error {
		if len(h.waiting) == 0 {
			return tx.Remove("offer/" + h.scope)
		}
		return tx.Put("offer/"+h.scope, outbox{h.waiting[0], h.waiting[1:]})
	})
	j.clearFailed = err != nil
	if err == nil {
		var next *job
		if len(h.waiting) > 0 {
			next = h.waiting[0].job()
			h.waiting = h.waiting[1:]
		}
		h.setOutgoing(next)
	}
	return err
}

// Queue lists stable local archive numbers so a delayed cancel cannot
// accidentally remove a new head after a delivery.
func (h *Hub) Queue() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.group {
		return h.roomFiles()
	}
	j := h.outgoing()
	if !h.durable() || j == nil || !j.confirmed {
		return "No queued files."
	}
	lines := []string{"File queue (oldest first). /cancel N uses the archive number."}
	for _, item := range append([]queuedFile{j.queued()}, h.waiting...) {
		lines = append(lines, fmt.Sprintf("#%d %s (%d bytes)", item.Number, item.Offer.Name, item.Offer.Size))
	}
	return strings.Join(lines, "\n")
}

func (h *Hub) CancelQueued(number int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.group {
		return h.cancelRoom(number)
	}
	j := h.outgoing()
	bad := errors.New("Use a file number from /queue.")
	if !h.durable() || j == nil || !j.confirmed {
		return bad
	}
	if number == j.number {
		if j.uploading {
			return errors.New("Upload in progress. Try again later.")
		}
		if len(j.peers) == 0 {
			if err := h.advance(j); err != nil {
				return err
			}
		} else {
			h.cancelActive()
			if j.clearFailed {
				return history.ErrLocked
			}
		}
		return nil
	}
	if j.clearFailed {
		return errQueueCleanup
	}
	for i, item := range h.waiting {
		if item.Number == number {
			next := slices.Delete(slices.Clone(h.waiting), i, i+1)
			err := h.vault.Update(func(tx *history.Tx) error {
				return tx.Put("offer/"+h.scope, outbox{j.queued(), next})
			})
			if err == nil {
				h.waiting = next
			}
			return err
		}
	}
	return bad
}

func (h *Hub) decision(id string) (string, error) {
	if !h.durable() {
		return "", nil
	}
	var answer string
	err := h.vault.View(func(tx *history.Tx) error {
		_, err := tx.Get("answer/"+h.scope+"/"+id, &answer)
		return err
	})
	return answer, err
}
