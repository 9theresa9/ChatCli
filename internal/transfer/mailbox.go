package transfer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Snapshot the immutable archived outbound file only when a confirmed,
// post-consent offer has not yet been durably hosted.
func (h *Hub) MailUpload(first int) (Packet, []byte, error) {
	return h.MailReplica(first, "")
}

// MailReplica can retry an already hosted file only for its exact queue
// entry. An absent ID requests a first upload. A busy job returns its
// offer without bytes so the caller can defer, not cancel, replication.
func (h *Hub) MailReplica(first int, id string) (Packet, []byte, error) {
	h.mu.Lock()
	j := h.outgoing()
	if !h.durable() || j == nil || !j.confirmed || j.number <= first || j.clearFailed || j.offer.Size > Limit ||
		id != "" && j.offer.ID != id || id == "" && j.hosted != 0 {
		h.mu.Unlock()
		return Packet{}, nil, nil
	}
	// The queue age limits new uploads. Previously hosted copies have
	// their own signed expiration and remain live until then.
	old := time.Since(time.UnixMilli(j.created)) >= 7*24*time.Hour
	if j.uploading || len(j.peers) > 0 || old {
		p := j.offer
		if old && id == "" {
			p = Packet{}
		}
		h.mu.Unlock()
		return p, nil, nil
	}
	j.uploading = true
	offer, number, scope := j.offer, j.number, h.scope
	h.mu.Unlock()
	var data []byte
	e := h.vault.View(func(t *history.Tx) error {
		info, b, e := t.File(scope, number)
		if e != nil || !info.Sent || len(b) != offer.Size || fmt.Sprintf("%x", sha256.Sum256(b)) != offer.Digest {
			return history.ErrLocked
		}
		data = b
		return nil
	})
	if e != nil {
		h.EndUpload(offer.ID)
	}
	return offer, data, e
}

// MailPending reports whether the same signed invitation is still live.
// A direct delivery or local cancellation also retires relay copies.
func (h *Hub) MailPending(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.outgoing()
	return h.durable() && j != nil && j.confirmed && !j.clearFailed && j.offer.ID == id
}

func (h *Hub) MailResult(id, state string, expiry int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.outgoing()
	if !h.durable() || j == nil || !j.confirmed || j.offer.ID != id {
		return nil
	}
	switch state {
	case "Queued":
		if expiry <= 0 || j.clearFailed {
			return fmt.Errorf("invalid hosting expiry or completed offer")
		}
		err := h.vault.Update(func(t *history.Tx) error {
			return t.Put("offer/"+h.scope, outbox{queuedFile{j.offer, j.number, j.created, expiry}, h.waiting})
		})
		if err == nil {
			j.hosted = expiry
		}
		return err
	case "Delivered", "Declined":
		// Only terminal decisions may release the durable queue slot.
	default:
		return fmt.Errorf("unknown file delivery state %q", state)
	}
	// A signed receipt can race a direct retry. Drop an unsent offer or
	// withdraw one already sent before releasing the local queue slot.
	for l := range j.peers {
		if l.control == nil {
			l.control = &Packet{ID: id, Op: "cancel"}
		} else if l.control.Op == "offer" && l.control.ID == id {
			l.control = nil
		}
		delete(j.peers, l)
	}
	if err := h.advance(j); err != nil {
		return err
	}
	h.note = "File: " + state
	return nil
}

func (j *job) matchesOffer(p Packet) bool {
	o := j.offer
	return o.ID == p.ID && o.Name == p.Name && o.Size == p.Size && o.Digest == p.Digest
}

// Hosting expired. Preserve the original invitation number and consent
// only for the same authenticated peer and the same file metadata.
func (h *Hub) resumeDirect(l *Link) {
	j := h.active
	delete(h.links, j.remote)
	delete(j.peers, j.remote)
	j.remote = nil
	s := &stream{last: time.Now()}
	j.peers[l] = s
	if j.confirmed {
		h.accept(j, l, s)
	}
}

// An offline invitation follows the same Answer, validation, cancellation,
// archive and replay paths as a direct transfer. It has no outgoing link.
func (h *Hub) MailOffer(ctx context.Context, p Packet) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Serialize publication with ClearMailPreview after subscription cancellation.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !h.durable() || !validOffer(p) {
		return "", history.ErrLocked
	}
	if answer, err := h.decision(p.ID); err != nil || answer != "" {
		return answer, err
	}
	if j := h.active; j != nil && !j.canPark(nil) {
		if j.incoming && j.remote != nil && j.matchesOffer(p) && j.confirmed {
			return "accept", nil
		}
		return "", nil
	}
	h.beginInvitation(nil, p)
	return "", nil
}

// Return only a committed decision. A failed local write keeps consent
// and the relay copy, so the next poll can retry from byte zero.
func (h *Hub) MailReceive(p Packet, b []byte) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.active
	if j == nil || !j.incoming || !j.confirmed || !j.matchesOffer(p) {
		return "", history.ErrLocked
	}
	if j.remote == nil {
		// A direct retry took over while the relay body was in flight.
		return "", nil
	}
	l := j.remote
	s := j.peers[l]
	if s.phase != phaseReceiving && s.phase != phaseRetry {
		return "", history.ErrLocked
	}
	l.control = nil
	h.finishReceive(l, j, s, b)
	if h.active == j {
		s.phase = phaseRetry
	}
	if direct := j.directRetry; direct != nil && h.links[direct] {
		if h.active == j {
			h.resumeDirect(direct)
		} else if l.control != nil {
			direct.control = l.control
		}
	}
	if l.control == nil {
		if h.active == j && j.remote == l && j.mailRevoked {
			h.finish(l, stopped, "Mailbox invitation unavailable")
		}
		return "", history.ErrLocked
	}
	return l.control.Op, nil
}
func (h *Hub) ClearMailPreview() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if j := h.active; j != nil && j.remote != nil {
		if j.peers[j.remote].phase == phaseSaving {
			j.mailRevoked = true
			return
		}
		h.finish(j.remote, stopped, "Mailbox invitation unavailable")
	}
}

func (h *Hub) EndUpload(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if j := h.outgoing(); j != nil && j.offer.ID == id {
		j.uploading = false
		if j != h.active {
			return
		}
		// A link may have attached during the upload. Resume immediately
		// on failure, or let Next pick up a successfully hosted offer later.
		now := time.Now()
		for l := range h.links {
			h.invite(l, now)
		}
	}
}
