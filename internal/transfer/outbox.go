package transfer

import (
	"crypto/sha256"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"strings"
	"time"
)

// A direct conversation has one durable outgoing slot. Only the encrypted
// archive owns the bytes while offline. A reconnect starts from byte zero.
type queuedFile struct {
	Offer           Packet
	Number          int
	Created, Hosted int64
}

func (h *Hub) durable() bool { return h.vault != nil && !h.group && h.scope != "" }

// The outgoing slot survives an incoming invitation. Caller holds h.mu.
func (h *Hub) outgoing() *job {
	if j := h.active; j != nil && j.incoming {
		return j.parked
	}
	return h.active
}

func (h *Hub) restore() error {
	if !h.durable() {
		return nil
	}
	var q queuedFile
	return h.vault.View(func(tx *history.Tx) error {
		ok, e := tx.Get("offer/"+h.scope, &q)
		if ok && e == nil {
			// Older builds queued undecodable pictures as ordinary files.
			// Keep the archive intact, but never automatically invite for those entries.
			if pictureFormat(q.Offer.Name) != "" {
				info, err := tx.Info(h.scope, q.Number)
				if err != nil || !info.Sent || info.Name != q.Offer.Name || info.Size != q.Offer.Size {
					return history.ErrLocked
				}
				if !strings.Contains(info.Ref.Path, "/Pictures/") {
					h.note = "Image rejected. Old queue entry was not a validated picture. Choose a valid image."
					return nil
				}
			}
			h.active = &job{offer: q.Offer, number: q.Number, created: q.Created, hosted: q.Hosted, confirmed: true, peers: make(map[*Link]*stream)}
		}
		return e
	})
}

func (j *job) hostedAt(now time.Time) bool { return j.hosted > now.Unix() }

func (j *job) stageOffer(l *Link, s *stream, now time.Time) {
	s.phase, s.last = phaseWaiting, now
	p := j.offer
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
	if !h.durable() {
		return false
	}
	return h.vault.View(func(tx *history.Tx) error {
		_, data, e := tx.File(h.scope, j.number)
		if e != nil || len(data) != j.offer.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != j.offer.Digest {
			return history.ErrLocked
		}
		j.data = data
		return nil
	}) == nil
}

// A failed deletion must not make a terminal offer eligible for retry.
func (h *Hub) clearOffer(j *job) error {
	if !h.durable() {
		return nil
	}
	err := h.vault.Update(func(tx *history.Tx) error { return tx.Remove("offer/" + h.scope) })
	j.clearFailed = err != nil
	return err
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
