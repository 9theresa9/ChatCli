// Package transfer owns file offers on already authenticated live links.
// It never looks up peers, adds connections, or forwards files.
package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"image/png"
	"sync"
	"sync/atomic"
	"time"
)

const Chunk = 12 << 10
const idle = 90 * time.Second

type Packet struct {
	ID        string
	Op        string
	Name      string `json:",omitempty"`
	Size      int    `json:",omitempty"`
	Digest    string `json:",omitempty"`
	Offset    int    `json:",omitempty"`
	Resume    bool   `json:",omitempty"`
	Broadcast bool   `json:",omitempty"`
	Data      []byte `json:",omitempty"`
}
type Link struct {
	h         *Hub
	peer      string
	control   *Packet
	version   uint64
	since     uint64
	selfSince uint64
	retry     time.Time
}

type streamPhase uint8

const (
	phasePending streamPhase = iota // local draft or unanswered incoming invitation
	phaseWaiting                    // outgoing offer awaiting consent
	phaseSending
	phaseAwaitingAck
	phaseReceiving
	phaseSaving
	phaseRetry // accepted mailbox download waiting for a local write retry
)

type stream struct {
	phase  streamPhase
	offset int
	last   time.Time
}

func (s *stream) timedOut(now time.Time, durable bool) bool {
	// A durable offer waits for consent until explicitly answered or cancelled.
	if s.phase == phaseSaving || durable && s.phase == phaseWaiting {
		return false
	}
	return now.Sub(s.last) > idle
}

type job struct {
	// A crossed invitation temporarily owns the parked, already encrypted
	// send. Its durable slot survives decline, link loss and process exit.
	parked          *job
	uploading       bool
	clearFailed     bool // the peer has already answered, retry only local cleanup
	remote          *Link
	directRetry     *Link // matching direct offer received during a mailbox commit
	mailRevoked     bool  // finish the current save, but do not wait for another poll
	created, hosted int64
	number          int
	offer           Packet
	incoming        bool
	data            []byte
	peers           map[*Link]*stream
	confirmed       bool
	done, failed    int
	thumbnail       string
	version         uint64
}
type Hub struct {
	vault           *history.Store
	group           bool
	scope, tempName string
	temporary       []byte
	mu              sync.Mutex
	dir             string
	links           map[*Link]bool
	active          *job
	extra           *job // one unconfirmed preview alongside an existing private transfer
	waiting         []queuedFile
	serial          int
	inboxRevision   *atomic.Uint64
	note, saved     string
	reading         bool
	previewError    string
	version         uint64
	since           uint64
	members         map[string]uint64
	roomQueue       []roomOffer
}

func New(dir string) *Hub { return &Hub{dir: dir, links: make(map[*Link]bool)} }

// TrackInvitations invalidates the contact list without calling back into
// the client while the hub lock is held.
func (h *Hub) TrackInvitations(revision *atomic.Uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.inboxRevision = revision
}

func (h *Hub) invitationChanged() {
	if h.inboxRevision != nil {
		h.inboxRevision.Add(1)
	}
}

func (h *Hub) Attach(id string) *Link { return h.AttachAt(id, 0) }

func (h *Hub) AttachAt(id string, version uint64) *Link {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := &Link{h: h, peer: id, version: version, since: h.members[id], selfSince: h.since}
	if version != h.version || version != 0 && h.members[id] == 0 {
		return l
	}
	if !h.group && h.scope != id {
		// A late connection cannot switch an explicitly selected archive
		// or join another private link's transfer.
		if h.durable() || len(h.links) != 0 || h.focusLocked(id) != nil {
			return l
		}
	}
	h.links[l] = true
	h.invite(l, time.Now())
	return l
}
func (l *Link) Close() {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.links, l)
	h.finish(l, linkLost, "Disconnected")
}

type outcome uint8

const (
	linkLost outcome = iota
	stopped
	completed
)

func (h *Hub) finish(l *Link, result outcome, note string) {
	j := h.active
	if j == nil || j.peers[l] == nil {
		return
	}
	if result == linkLost && j.peers[l].phase == phaseSaving {
		// The committed answer will be available on the next link.
		return
	}
	if h.durable() && j.incoming && j.remote == nil && j.offer.Resume && (j.peers[l].phase == phaseReceiving || j.peers[l].phase == phaseSaving) {
		if result == linkLost && len(j.data) > 0 {
			h.checkpoint(j)
		} else if result == stopped {
			if err := h.vault.Update(func(tx *history.Tx) error { return discardPartial(tx, h.scope, j.offer.ID) }); err != nil {
				note = "Could not remove partial file. Check disk."
			}
		}
	}
	delete(j.peers, l)
	if l == j.remote {
		delete(h.links, l)
	}
	if h.durable() && !j.incoming && j.confirmed {
		if result == linkLost {
			j.data = nil
			return
		}
		if h.advance(j) != nil {
			return
		}
	}
	if h.group && !j.incoming && j.offer.Broadcast && result != linkLost && l.version == h.version {
		if err := h.dropRoom(j.number, l.peer); err != nil {
			l.retry = time.Now().Add(idle)
			note = "Cannot update room queue. Check disk."
		}
	}
	if result == completed {
		j.done++
	} else {
		j.failed++
	}
	if len(j.peers) > 0 {
		return
	}
	if j.incoming && !j.confirmed {
		h.invitationChanged()
	}
	if h.active == j {
		h.active = j.parked
	}
	h.note = note
	if !j.incoming && j.confirmed {
		h.note = fmt.Sprintf("File: %d delivered, %d declined or interrupted. %s", j.done, j.failed, note)
	}
}

// Prepare reserves the peer set synchronously. The caller runs the returned
// work off the UI thread. A cancelled or disconnected preview cannot reappear.
func (h *Hub) Prepare(path string) (func(), error) {
	return h.prepare(func() (string, []byte, error) { return ReadSource(path) }, false)
}

// PreparePNG reads only after an explicit clipboard command. The returned
// work owns the snapshot and runs the regular picture gate before preview.
func (h *Hub) PreparePNG(read func() ([]byte, error)) (func(), error) {
	return h.prepare(func() (string, []byte, error) {
		data, err := read()
		if err == nil && (len(data) == 0 || len(data) > Limit) {
			err = errors.New("Clipboard image must be 1 byte to 8 MiB.")
		}
		return "clipboard.png", data, err
	}, true)
}

func (h *Hub) prepare(read func() (string, []byte, error), clipboard bool) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if out := h.outgoing(); out != nil && out.clearFailed {
		return nil, errQueueCleanup
	}
	if h.reading || h.extra != nil || h.active != nil && (!h.durable() || !h.active.confirmed && !h.active.incoming) {
		return nil, errors.New("Transfer busy. Use /cancel first.")
	}
	if h.durable() && len(h.waiting) >= queueLimit-1 {
		return nil, errors.New("File queue full. Use /queue and /cancel N.")
	}
	peers := make(map[*Link]*stream)
	if h.active == nil {
		for l := range h.links {
			if l.current() && l.control == nil {
				peers[l] = &stream{last: time.Now()}
			}
		}
	}
	if len(peers) == 0 && !h.durable() && len(h.members) == 0 {
		return nil, errors.New("No online peers with file support.")
	}
	j := &job{peers: peers, version: h.version}
	if h.active != nil {
		h.extra = j
	} else {
		h.active = j
	}
	h.reading = true
	h.previewError = ""
	return func() {
		name, data, e := read()
		var thumb string
		if e == nil {
			img, err := decodePicture(name, data)
			e = err
			if clipboard && e == nil {
				// Re-encode only pixels. Never send clipboard metadata, trailing
				// data or unused bytes from an OS allocation.
				var sanitized bytes.Buffer
				if png.Encode(&sanitized, img) != nil || sanitized.Len() > Limit {
					e = errors.New("Clipboard PNG exceeds 8 MiB.")
				}
				clear(data)
				data = sanitized.Bytes()
				thumb = thumbnail(img, true)
			}
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		h.mu.Lock()
		defer h.mu.Unlock()
		h.reading = false
		if h.active != j && h.extra != j {
			return
		}
		if e != nil {
			if h.extra == j {
				h.previewError = e.Error()
			} else {
				h.note = e.Error()
			}
			h.cancelPreview()
			return
		}
		j.data, j.thumbnail = data, thumb
		j.offer = Packet{ID: hex.EncodeToString(randBytes()), Op: "offer", Name: name, Size: len(data), Digest: digest}
	}, nil
}

var errQueueCleanup = errors.New("Cannot update file queue. Check disk and use /cancel to clear it.")

func (h *Hub) Confirm() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.preview()
	if j == nil || j.data == nil {
		return errors.New("Preview a file before confirming.")
	}
	if out := h.outgoing(); out != nil && out.clearFailed {
		return errQueueCleanup
	}
	if h.group && (len(j.peers) == 0 || j.version != h.version) {
		return errors.New("No current online preview. Check room members or use /confirm all.")
	}
	if h.vault != nil {
		peer := h.scope
		if h.group {
			peer = "room"
		}
		j.created = time.Now().UnixMilli()
		number, e := h.storeFile(h.scope, peer, j.offer, true, j.data, j.created, "")
		j.number = number
		if e != nil {
			h.note = "Cannot archive. Check disk space. No invitation sent."
			h.cancelPreview()
			return errors.New(h.note)
		}
	}
	j.confirmed = true
	j.thumbnail = ""
	if h.durable() {
		j.data = nil
		if j == h.extra {
			h.extra = nil
			if h.outgoing() == nil {
				h.setOutgoing(j)
			} else {
				h.waiting = append(h.waiting, j.queued())
			}
			return nil
		}
	}
	now := time.Now()
	for l, s := range j.peers {
		j.stageOffer(l, s, now)
	}
	return nil
}

// The parked slot contains metadata only. Never interrupt accepted data,
// an in-flight upload or a failed attempt to clear a previous decision.
func (j *job) canPark(l *Link) bool {
	if j == nil || j.incoming || !j.confirmed || j.clearFailed || j.uploading {
		return false
	}
	if len(j.peers) == 0 {
		// A direct-only send may never become eligible for hosting.
		return true
	}
	s := j.peers[l]
	return len(j.peers) == 1 && s != nil && s.phase == phaseWaiting
}

// A nil link represents an authenticated mailbox invitation. Both paths
// publish exactly one invitation number and await the same user decision.
func (h *Hub) beginInvitation(l *Link, p Packet) {
	j := &job{offer: p, incoming: true, parked: h.active}
	if l == nil {
		l = &Link{h: h, peer: h.scope}
		h.links[l] = true
		j.remote = l
	}
	j.peers = map[*Link]*stream{l: {phase: phasePending, last: time.Now()}}
	h.active = j
	h.serial++
	h.invitationChanged()
}

func (h *Hub) Answer(number int, accept bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.active
	if j == nil || !j.incoming || number != h.serial || j.confirmed {
		return
	}
	for l, s := range j.peers {
		if !accept {
			h.decline(l, "Declined")
			return
		}
		j.confirmed = true
		h.invitationChanged()
		h.accept(j, l, s)
	}
}

func (h *Hub) accept(j *job, l *Link, s *stream) {
	s.phase = phaseReceiving
	s.last = time.Now()
	l.control = &Packet{ID: j.offer.ID, Op: "accept"}
	if j.remote == nil {
		j.data = make([]byte, 0, j.offer.Size)
		if h.durable() && j.offer.Resume {
			h.resume(j, l, s)
		}
	}
}
func (h *Hub) decline(l *Link, why string) {
	if key := l.roomAnswer(h.active.offer); h.active.incoming && key != "" {
		if err := h.vault.Update(func(tx *history.Tx) error { return tx.Put(key, "cancel") }); err != nil {
			h.previewError = "Cannot save decision. Check disk."
			return
		}
	}
	if h.active.incoming && h.durable() {
		if h.vault.Update(func(tx *history.Tx) error {
			if err := discardPartial(tx, h.scope, h.active.offer.ID); err != nil {
				return err
			}
			return tx.Put("answer/"+h.scope+"/"+h.active.offer.ID, "cancel")
		}) != nil {
			h.note = "Cannot save decision"
			return
		}
	}
	h.stop(l, why)
}
func (h *Hub) stop(l *Link, why string) {
	if h.active.confirmed || h.active.incoming {
		l.control = &Packet{ID: h.active.offer.ID, Op: "cancel"}
	}
	h.finish(l, stopped, why)
}
func (h *Hub) Cancel() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancelPreview() {
		return
	}
	h.cancelActive()
}

func (h *Hub) cancelActive() {
	j := h.active
	if j == nil || j.uploading {
		return
	}
	if h.group && !j.incoming && j.offer.Broadcast {
		if err := h.cancelRoom(j.number); err != nil {
			h.previewError = "Cannot cancel room file. Check disk."
		}
		return
	}
	if len(j.peers) == 0 {
		if j.confirmed && h.durable() && h.advance(j) != nil {
			return
		}
		h.note = "Cancelled"
		if j.hostedAt(time.Now()) {
			h.note = "Local queue cleared. A hosted copy may still arrive."
		}
		if h.active == j {
			h.active = nil
		}
		return
	}
	for l, s := range j.peers {
		if s.phase != phaseSaving {
			h.decline(l, "Cancelled")
		}
	}
}
func (h *Hub) Saved() string { h.mu.Lock(); defer h.mu.Unlock(); return h.saved }
func (h *Hub) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	status := h.status()
	if h.previewError != "" {
		return h.previewError + "\n" + status
	}
	return status
}

func (h *Hub) status() string {
	j := h.active
	if h.extra != nil {
		j = h.extra
	}
	if j == nil {
		return h.note
	}
	if j.clearFailed {
		return errQueueCleanup.Error()
	}
	if !j.incoming && !j.confirmed && j.data == nil {
		return "Reading file...  Esc Cancel or /cancel"
	}
	p := j.offer
	info := fmt.Sprintf("%s (%d bytes)", p.Name, p.Size)
	if j.incoming {
		for l, s := range j.peers {
			if !j.confirmed {
				if h.vault == nil {
					return fmt.Sprintf("File from #%s: %s\nTemporary only. /accept %d or /decline %d", l.peer[max(0, len(l.peer)-8):], info, h.serial, h.serial)
				}
				return fmt.Sprintf("File from #%s: %s\nEncrypted locally. /accept %d or /decline %d", l.peer[max(0, len(l.peer)-8):], info, h.serial, h.serial)
			}
			if s.phase == phaseRetry {
				return h.note + ". Check disk space. Will retry."
			}
			if s.phase == phaseSaving {
				return "Verifying and saving " + info
			}
			return fmt.Sprintf("Receiving %s  %d%%  /cancel", info, 100*s.offset/p.Size)
		}
	}
	if !j.incoming && !j.confirmed && h.group && len(h.members) > 0 {
		return j.thumbnail + fmt.Sprintf("%s   /confirm (%d online)   /confirm all (%d current members incl. offline)   /cancel", info, len(j.peers), len(h.members))
	}
	if len(j.peers) == 0 {
		if j.confirmed {
			if j.uploading {
				return "Pending: " + info + "   Uploading"
			}
			if j.hostedAt(time.Now()) {
				return "Queued: " + info + "   /cancel clears local queue only"
			}
			return "Pending: " + info + "   /cancel"
		}
		return j.thumbnail + "Queue " + info + " for this contact? /confirm or /cancel   Esc Cancel"
	}
	if !j.confirmed {
		return j.thumbnail + fmt.Sprintf("Offer %s to %d online peer(s)? /confirm or /cancel   Esc Cancel", info, len(j.peers))
	}
	sent := 0
	for _, s := range j.peers {
		sent += s.offset
	}
	return fmt.Sprintf("Offering %s  %d%%  %d delivered, %d skipped  /cancel", info, 100*sent/(len(j.peers)*p.Size), j.done, j.failed)
}
func (l *Link) Next() *Packet {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if !l.current() {
		return nil
	}
	if h.group && len(h.roomQueue) > 0 {
		h.inviteRoom(l, time.Now())
	}
	j := h.active
	if j != nil {
		now := time.Now()
		// Hosting may have expired, or a previous control packet just drained.
		if j.confirmed && j.peers[l] == nil {
			h.invite(l, now)
		}
		if s := j.peers[l]; s != nil {
			if s.phase == phaseSaving {
				return nil
			}
			if s.timedOut(now, h.durable()) {
				if h.group && j.offer.Broadcast {
					// No terminal decision was made. Release the slot for other
					// members and let the sender retry this encrypted snapshot.
					op := "cancel"
					if j.incoming {
						op = "busy"
					} else {
						l.retry = now.Add(idle)
					}
					l.control = &Packet{Op: op, ID: j.offer.ID}
					h.finish(l, linkLost, "Room transfer timed out. Will retry.")
				} else {
					h.stop(l, "Timed out")
				}
			} else if s.phase == phaseSending && l.control == nil {
				end := min(s.offset+Chunk, len(j.data))
				p := &Packet{ID: j.offer.ID, Op: "data", Offset: s.offset, Data: j.data[s.offset:end]}
				s.offset = end
				s.last = now
				if end == len(j.data) {
					s.phase = phaseAwaitingAck
				}
				return p
			}
		}
	}
	p := l.control
	l.control = nil
	return p
}
func (l *Link) Receive(p *Packet) {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if p == nil || !l.current() || len(p.ID) != 32 {
		return
	}
	j := h.active
	if p.Op == "offer" {
		if j != nil && j.remote != nil && l.control == nil && validOffer(*p) && j.matchesOffer(*p) {
			if j.peers[j.remote].phase == phaseSaving {
				j.directRetry = l
			} else {
				h.resumeDirect(l)
			}
			return
		}
		valid := validOffer(*p)
		park := h.durable() && valid && j.canPark(l)
		if l.control != nil {
			// Confirm may have staged our offer since Next. Only that
			// unsent offer can yield the control slot to an incoming one.
			if !park || l.control.Op != "offer" || l.control.ID != j.offer.ID {
				return
			}
		} else if park && j.peers[l] != nil && j.offer.ID < p.ID {
			// Both offers are already on the wire. The smaller ID goes first.
			return
		}
		if valid && h.group && p.Broadcast && j != nil {
			if j.offer.ID != p.ID {
				l.control = &Packet{ID: p.ID, Op: "busy"}
				// Crossed broadcasts yield to the lower offer ID.
				if j.offer.Broadcast && !j.incoming && j.offer.ID > p.ID {
					l.retry = time.Now().Add(10 * time.Second)
				}
			}
			return
		}
		if (j != nil && !park) || !valid {
			if j == nil || j.offer.ID != p.ID {
				l.control = &Packet{ID: p.ID, Op: "cancel"}
			}
			return
		}
		decision, err := h.decision(p.ID)
		if key := l.roomAnswer(*p); key != "" {
			err = h.vault.View(func(tx *history.Tx) error {
				_, e := tx.Get(key, &decision)
				return e
			})
		}
		if err != nil {
			h.note = "Cannot read file invitation history. Check disk."
			return
		}
		if park {
			// Next must re-invite after either a replayed decision or a
			// new invitation finishes. Keep the durable send intact.
			delete(j.peers, l)
			l.control = nil
		}
		if decision != "" {
			l.control = &Packet{ID: p.ID, Op: decision}
			return
		}
		h.beginInvitation(l, *p)
		return
	}
	if j == nil || p.ID != j.offer.ID {
		return
	}
	s := j.peers[l]
	if s == nil || s.phase == phaseSaving {
		return
	}
	switch {
	case p.Op == "busy" && h.group && j.offer.Broadcast && !j.incoming:
		if l.retry.Before(time.Now()) {
			l.retry = time.Now().Add(5 * time.Second)
		}
		h.finish(l, linkLost, "Room recipient busy. Will retry.")
	case p.Op == "cancel":
		l.control = nil
		h.finish(l, stopped, "Declined or cancelled")
	case p.Op == "accept" && s.phase == phaseWaiting && l.control == nil:
		if !h.load(j) {
			h.stop(l, "Cannot open encrypted snapshot")
			return
		}
		if p.Offset != 0 {
			if !h.durable() || p.Offset < 0 || p.Offset >= len(j.data) || p.Offset%Chunk != 0 || p.Digest != fmt.Sprintf("%x", sha256.Sum256(j.data[:p.Offset])) {
				h.stop(l, "Invalid resume request")
				return
			}
			s.offset = p.Offset
		}
		s.phase = phaseSending
		s.last = time.Now()
	case p.Op == "done" && (s.phase == phaseAwaitingAck || (h.durable() || h.group && j.offer.Broadcast) && s.phase == phaseWaiting):
		l.control = nil
		h.finish(l, completed, "Complete")
	case p.Op == "data" && s.phase == phaseReceiving && l.control == nil:
		if p.Offset != s.offset || len(p.Data) != min(Chunk, j.offer.Size-s.offset) {
			h.stop(l, "Invalid chunk")
			return
		}
		j.data = append(j.data, p.Data...)
		s.offset += len(p.Data)
		s.last = time.Now()
		if s.offset != j.offer.Size {
			if h.durable() && j.offer.Resume && (s.offset == Chunk || s.offset%blockSize == 0) {
				h.checkpoint(j)
			}
			return
		}
		h.finishReceive(l, j, s, j.data)
	default:
		h.stop(l, "Invalid file packet")
	}
}

// Direct links assemble chunks, mailbox deliveries already own a complete
// plaintext buffer. Both verify and commit outside the lock before replying.
func (h *Hub) finishReceive(l *Link, j *job, s *stream, data []byte) {
	s.phase = phaseSaving
	scope := h.scope
	h.mu.Unlock()
	valid := len(data) == j.offer.Size && fmt.Sprintf("%x", sha256.Sum256(data)) == j.offer.Digest
	var number int
	var e, pictureErr error
	if valid {
		_, pictureErr = decodePicture(j.offer.Name, data)
	}
	if valid && pictureErr == nil {
		number, e = h.storeFile(scope, l.peer, j.offer, false, data, 0, l.roomAnswer(j.offer))
	}
	h.mu.Lock()
	if h.active != j || j.peers[l] != s {
		return
	}
	if !valid || pictureErr != nil {
		why := "Checksum mismatch"
		if pictureErr != nil {
			why = pictureErr.Error()
		}
		if j.remote == l {
			h.decline(l, why)
		} else {
			h.stop(l, why)
		}
		return
	}
	if e != nil {
		if j.remote == l {
			h.note = "Could not save file"
		} else {
			h.stop(l, "Could not save file")
		}
		return
	}
	h.saved = fmt.Sprintf("Encrypted #%d", number)
	if h.vault == nil {
		h.temporary = data
		h.tempName = j.offer.Name
		h.saved = "Temporary #1"
	}
	l.control = &Packet{ID: j.offer.ID, Op: "done"}
	h.finish(l, completed, "Saved: "+h.saved+"   /files   /view")
}
func (l *Link) Receiving() bool {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active != nil && h.active.incoming && h.active.confirmed && h.active.peers[l] != nil
}
func (h *Hub) Incoming() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active != nil && h.active.incoming && !h.active.confirmed
}

func (l *Link) Pending() bool {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active != nil && h.active.incoming && !h.active.confirmed && h.active.peers[l] != nil
}

// CancelPreview discards only an unconfirmed local draft, including a pending read.
func (h *Hub) CancelPreview() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.cancelPreview() {
		return false
	}
	h.note = "Cancelled"
	return true
}

func (h *Hub) preview() *job {
	if h.extra != nil {
		return h.extra
	}
	if j := h.active; j != nil && !j.incoming && !j.confirmed {
		return j
	}
	return nil
}

func (h *Hub) cancelPreview() bool {
	if h.extra != nil {
		h.extra = nil
		return true
	}
	if h.preview() == nil {
		return false
	}
	h.active = nil
	return true
}

func (h *Hub) Previewing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.preview() != nil
}

func validOffer(p Packet) bool {
	_, e := hex.DecodeString(p.ID)
	digest, d := hex.DecodeString(p.Digest)
	return p.Op == "offer" && len(p.ID) == 32 && e == nil && d == nil && len(digest) == 32 && safeName(p.Name) && p.Size >= 1 && p.Size <= Limit && len(p.Data) == 0
}
