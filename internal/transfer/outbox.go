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
func (h *Hub) invite(l *Link) {
	j := h.active
	if !h.durable() || j == nil || j.incoming || j.clearFailed || j.uploading || j.peers[l] != nil || l.control != nil || j.hosted > time.Now().Unix() {
		return
	}
	s := &stream{last: time.Now()}
	j.peers[l] = s
	if j.confirmed {
		s.phase = "waiting"
		p := j.offer
		l.control = &p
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
func (h *Hub) clearOffer() bool {
	if !h.durable() {
		return true
	}
	return h.vault.Update(func(tx *history.Tx) error { return tx.Remove("offer/" + h.scope) }) == nil
}
func (h *Hub) replay(l *Link, p *Packet) bool {
	if !h.durable() {
		return false
	}
	var result string
	if h.vault.View(func(tx *history.Tx) error { _, e := tx.Get("answer/"+h.scope+"/"+p.ID, &result); return e }) != nil {
		return true
	}
	if result == "" {
		return false
	}
	l.control = &Packet{ID: p.ID, Op: result}
	return true
}
