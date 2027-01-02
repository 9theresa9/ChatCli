package transfer

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Keep at most one interrupted private receive per verified contact. Every
// checkpoint commits one encrypted block and its high-water mark atomically.
const blockSize = 16 * Chunk

type partial struct {
	Offer  Packet
	Offset int
	Until  int64
}

func (p partial) valid() bool {
	return validOffer(p.Offer) && p.Offset > 0 && p.Offset < p.Offer.Size && p.Offset%Chunk == 0
}

func partKey(scope, id string, offset int) string {
	return fmt.Sprintf("partial/%s/%s/%d", scope, id, offset/blockSize)
}

func discardPartial(tx *history.Tx, scope, id string) error {
	var p partial
	key := "partial/" + scope
	ok, err := tx.Get(key, &p)
	if err != nil || !ok || id != "" && p.Offer.ID != id {
		return err
	}
	if !p.valid() {
		return history.ErrLocked
	}
	for off := 0; off < p.Offset; off += blockSize {
		if err := tx.Remove(partKey(scope, p.Offer.ID, off)); err != nil {
			return err
		}
	}
	return tx.Remove(key)
}

// Forget removes only pending transport state, keeping the local archive.
func Forget(tx *history.Tx, scope string) error {
	if err := discardLarge(tx, scope, true, ""); err != nil {
		return err
	}
	if err := discardLarge(tx, scope, false, ""); err != nil {
		return err
	}
	if err := discardPartial(tx, scope, ""); err != nil {
		return err
	}
	return tx.Remove("offer/" + scope)
}

func (h *Hub) checkpoint(j *job) {
	end := len(j.data)
	start := (end - 1) / blockSize * blockSize
	err := h.vault.Update(func(tx *history.Tx) error {
		key := "partial/" + h.scope
		if start == 0 {
			if err := discardPartial(tx, h.scope, ""); err != nil {
				return err
			}
		} else {
			var prior partial
			ok, err := tx.Get(key, &prior)
			if err != nil || !ok || !prior.valid() || !j.matchesOffer(prior.Offer) || prior.Offset < start {
				return history.ErrLocked
			}
		}
		if err := tx.Put(partKey(h.scope, j.offer.ID, start), j.data[start:]); err != nil {
			return err
		}
		return tx.Put(key, partial{j.offer, end, time.Now().Add(7 * 24 * time.Hour).Unix()})
	})
	if err != nil {
		// Transfer can continue and the last successful checkpoint is intact.
		h.note = "Could not save resume progress. Check disk."
	}
}

// Only an explicit acceptance can reopen a partial. The sender verifies the
// prefix against its own immutable snapshot before skipping any bytes.
func (h *Hub) resume(j *job, l *Link, s *stream) {
	data := j.data
	err := h.vault.View(func(tx *history.Tx) error {
		var p partial
		ok, err := tx.Get("partial/"+h.scope, &p)
		if err != nil || !ok || !p.valid() || !j.matchesOffer(p.Offer) || p.Until <= time.Now().Unix() {
			return err
		}
		for off := 0; off < p.Offset; off += blockSize {
			var block []byte
			ok, err := tx.Get(partKey(h.scope, p.Offer.ID, off), &block)
			if err != nil || !ok || len(block) != min(blockSize, p.Offset-off) {
				return history.ErrLocked
			}
			data = append(data, block...)
			clear(block)
		}
		return nil
	})
	if err != nil || len(data) == 0 {
		clear(data)
		return
	}
	j.data, s.offset = data, len(data)
	l.control.Offset = s.offset
	l.control.Digest = fmt.Sprintf("%x", sha256.Sum256(data))
}
