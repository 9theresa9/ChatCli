package transfer

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Each room owns its own encrypted vault. A delivery is bound to the signed
// admission version of each recipient, never to the current online list.
type roomOffer struct {
	queuedFile
	SenderSince uint64
	Remaining   map[string]uint64
}

const roomQueueKey = "room-file-queue"

func RoomHub(dir string, vault *history.Store) (*Hub, error) {
	h := Archived(dir, vault, true)
	err := vault.View(func(tx *history.Tx) error {
		if _, err := tx.Get(roomQueueKey, &h.roomQueue); err != nil {
			return err
		}
		if len(h.roomQueue) > queueLimit {
			return history.ErrLocked
		}
		last := 0
		for _, item := range h.roomQueue {
			if item.SenderSince == 0 || !item.Offer.Broadcast || !validOffer(item.Offer) || item.Number <= last || len(item.Remaining) == 0 || len(item.Remaining) > 9 {
				return history.ErrLocked
			}
			last = item.Number
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := h.loadPolicy(); err != nil {
		return nil, err
	}
	if err := h.expireFiles(time.Now()); err != nil {
		return nil, err
	}
	return h, nil
}

// SetRoster takes ownership of the verified roster excluding the local ID.
// A stale admission can never become current again, even across a restart.
func (h *Hub) SetRoster(version, since uint64, members map[string]uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.version, h.since, h.members = version, since, members
	h.roomQueue = slices.DeleteFunc(h.roomQueue, func(q roomOffer) bool {
		maps.DeleteFunc(q.Remaining, func(id string, since uint64) bool { return since == 0 || members[id] != since })
		return q.SenderSince != since || len(q.Remaining) == 0
	})
}

// ConfirmAll explicitly expands a room preview to the full current roster.
// A roster change requires a fresh preview and explicit confirmation.
func (h *Hub) ConfirmAll() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.preview()
	if !h.group || h.vault == nil || j == nil || j.data == nil || h.since == 0 || len(h.members) == 0 || j.version != h.version {
		return errors.New("Preview a file with the current room members first.")
	}
	if len(h.roomQueue) >= queueLimit {
		return errors.New("Room queue full. Use /queue and /cancel N.")
	}
	j.created = time.Now().UnixMilli()
	q := roomOffer{queuedFile: j.queued(), SenderSince: h.since, Remaining: maps.Clone(h.members)}
	q.Offer.Broadcast = true
	err := h.vault.Update(func(tx *history.Tx) error {
		n, err := tx.AddFile(h.scope, "room", q.Offer.Name, true, pictureFormat(q.Offer.Name) != "", j.data)
		if err != nil {
			return err
		}
		q.Number = n
		return tx.Put(roomQueueKey, append(h.roomQueue, q))
	})
	if err != nil {
		return errors.New("Cannot archive. Check disk space. No invitation sent.")
	}
	h.roomQueue = append(h.roomQueue, q)
	h.active = nil
	h.note = "Queued for current members. /queue"
	return nil
}

func (h *Hub) roomFiles() string {
	if len(h.roomQueue) == 0 {
		return "No queued files."
	}
	rows := []string{"Room file queue. /cancel N uses the archive number."}
	for _, q := range h.roomQueue {
		rows = append(rows, fmt.Sprintf("#%d %s (%d bytes), %d pending", q.Number, q.Offer.Name, q.Offer.Size, len(q.Remaining)))
	}
	return strings.Join(rows, "\n")
}

func (h *Hub) inviteRoom(l *Link, now time.Time) {
	if l.control != nil || now.Before(l.retry) || h.active != nil && (!h.active.offer.Broadcast || h.active.incoming || h.active.peers[l] != nil) {
		return
	}
	for _, q := range h.roomQueue {
		if since := q.Remaining[l.peer]; since == 0 || since != h.members[l.peer] {
			continue
		}
		if h.active == nil {
			h.active = q.job()
		}
		j := h.active
		if j.number == q.Number {
			s := &stream{}
			j.peers[l] = s
			j.stageOffer(l, s, now)
		}
		return
	}
}

// Empty peer removes the entire local item. Otherwise release only the
// authenticated recipient's slot after their terminal answer.
func (h *Hub) dropRoom(number int, peer string) error {
	for i, q := range h.roomQueue {
		if q.Number != number {
			continue
		}
		next := slices.Clone(h.roomQueue)
		if peer == "" || len(q.Remaining) == 1 && q.Remaining[peer] != 0 {
			next = slices.Delete(next, i, i+1)
		} else {
			next[i].Remaining = maps.Clone(q.Remaining)
			delete(next[i].Remaining, peer)
		}
		err := h.vault.Update(func(tx *history.Tx) error {
			if len(next) == 0 {
				return tx.Remove(roomQueueKey)
			}
			return tx.Put(roomQueueKey, next)
		})
		if err != nil {
			return history.ErrLocked
		}
		h.roomQueue = next
		return nil
	}
	return errors.New("Use a file number from /queue.")
}

func (h *Hub) cancelRoom(number int) error {
	if err := h.dropRoom(number, ""); err != nil {
		return err
	}
	if j := h.active; j != nil && !j.incoming && j.number == number && j.offer.Broadcast {
		for l := range j.peers {
			l.control = &Packet{Op: "cancel", ID: j.offer.ID}
		}
		h.active = nil
	}
	h.note = "Room queue entry cancelled."
	return nil
}

func (l *Link) current() bool {
	return l.h.links[l] && l.version == l.h.version
}

func (l *Link) roomAnswer(offer Packet) string {
	if !offer.Broadcast || l.since == 0 || !l.h.group || l.h.vault == nil {
		return ""
	}
	return fmt.Sprintf("room-answer/%d/%s/%d/%s", l.selfSince, l.peer, l.since, offer.ID)
}
