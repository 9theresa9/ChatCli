// Package transfer owns ephemeral offers on already authenticated live links.
// It never looks up peers, adds connections, forwards, or records history.
package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

const Chunk = 12 << 10
const idle = 90 * time.Second

type Packet struct {
	ID     string
	Op     string
	Name   string `json:",omitempty"`
	Size   int    `json:",omitempty"`
	Digest string `json:",omitempty"`
	Offset int    `json:",omitempty"`
	Data   []byte `json:",omitempty"`
}
type Link struct {
	h       *Hub
	peer    string
	control *Packet
}
type stream struct {
	phase  string
	offset int
	last   time.Time
}
type job struct {
	offer        Packet
	incoming     bool
	data         []byte
	peers        map[*Link]*stream
	confirmed    bool
	done, failed int
}
type Hub struct {
	mu          sync.Mutex
	dir         string
	links       map[*Link]bool
	active      *job
	serial      int
	note, saved string
	reading     bool
}

func New(dir string) *Hub { return &Hub{dir: dir, links: make(map[*Link]bool)} }
func (h *Hub) Attach(id string) *Link {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := &Link{h: h, peer: id}
	h.links[l] = true
	return l
}
func (l *Link) Close() {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.links, l)
	h.finish(l, "Disconnected", false)
}
func (h *Hub) finish(l *Link, note string, success bool) {
	j := h.active
	if j == nil || j.peers[l] == nil {
		return
	}
	delete(j.peers, l)
	if success {
		j.done++
	} else {
		j.failed++
	}
	if len(j.peers) > 0 {
		return
	}
	h.active = nil
	h.note = note
	if !j.incoming && j.confirmed {
		h.note = fmt.Sprintf("File: %d delivered, %d declined or interrupted. %s", j.done, j.failed, note)
	}
}

// Prepare reserves the peer set synchronously. The caller runs the returned
// work off the UI thread. A cancelled or disconnected preview cannot reappear.
func (h *Hub) Prepare(path string) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active != nil || h.reading {
		return nil, errors.New("Transfer busy. Use /cancel first.")
	}
	peers := make(map[*Link]*stream)
	for l := range h.links {
		if l.control == nil {
			peers[l] = &stream{last: time.Now()}
		}
	}
	if len(peers) == 0 {
		return nil, errors.New("No online peers with file support.")
	}
	j := &job{peers: peers}
	h.active = j
	h.reading = true
	h.note = ""
	return func() {
		name, data, e := readSource(path)
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		h.mu.Lock()
		defer h.mu.Unlock()
		h.reading = false
		if h.active != j {
			return
		}
		if e != nil {
			h.note = e.Error()
			h.active = nil
			return
		}
		j.data = data
		j.offer = Packet{ID: hex.EncodeToString(randBytes()), Op: "offer", Name: name, Size: len(data), Digest: digest}
	}, nil
}
func (h *Hub) Confirm() {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.active
	if j == nil || j.incoming || j.confirmed || j.data == nil {
		return
	}
	j.confirmed = true
	for l, s := range j.peers {
		s.phase = "waiting"
		s.last = time.Now()
		p := j.offer
		l.control = &p
	}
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
			h.stop(l, "Declined")
			return
		}
		j.confirmed = true
		s.phase = "receiving"
		s.last = time.Now()
		j.data = make([]byte, 0, j.offer.Size)
		l.control = &Packet{ID: j.offer.ID, Op: "accept"}
	}
}
func (h *Hub) stop(l *Link, why string) {
	if h.active.confirmed || h.active.incoming {
		l.control = &Packet{ID: h.active.offer.ID, Op: "cancel"}
	}
	h.finish(l, why, false)
}
func (h *Hub) Cancel() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active != nil {
		for l, s := range h.active.peers {
			if s.phase == "saving" {
				continue
			}
			h.stop(l, "Cancelled")
		}
	}
}
func (h *Hub) Saved() string { h.mu.Lock(); defer h.mu.Unlock(); return h.saved }
func (h *Hub) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	j := h.active
	if j == nil {
		return h.note
	}
	if !j.incoming && j.data == nil {
		return "Reading file...  /cancel"
	}
	p := j.offer
	info := fmt.Sprintf("%s (%d bytes)", p.Name, p.Size)
	if j.incoming {
		for l, s := range j.peers {
			if !j.confirmed {
				return fmt.Sprintf("File from #%s: %s\nSaved unencrypted. /accept %d or /decline %d", l.peer[max(0, len(l.peer)-8):], info, h.serial, h.serial)
			}
			if s.phase == "saving" {
				return "Verifying and saving " + info
			}
			return fmt.Sprintf("Receiving %s  %d%%  /cancel", info, 100*s.offset/p.Size)
		}
	}
	if !j.confirmed {
		return fmt.Sprintf("Offer %s to %d online peer(s)? /confirm or /cancel", info, len(j.peers))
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
	if !h.links[l] {
		return nil
	}
	j := h.active
	if j != nil {
		if s := j.peers[l]; s != nil {
			if s.phase == "saving" {
				return nil
			}
			if time.Since(s.last) > idle {
				h.stop(l, "Timed out")
			} else if s.phase == "sending" && l.control == nil {
				end := min(s.offset+Chunk, len(j.data))
				p := &Packet{ID: j.offer.ID, Op: "data", Offset: s.offset, Data: j.data[s.offset:end]}
				s.offset = end
				s.last = time.Now()
				if end == len(j.data) {
					s.phase = "ack"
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
	if p == nil || !h.links[l] || len(p.ID) != 32 {
		return
	}
	j := h.active
	if p.Op == "offer" {
		if _, err := hex.DecodeString(p.ID); err != nil {
			return
		}
		digest, e := hex.DecodeString(p.Digest)
		if j != nil || l.control != nil || e != nil || len(digest) != 32 || !safeName(p.Name) || p.Size < 1 || p.Size > Limit || len(p.Data) > 0 {
			if l.control == nil && (j == nil || j.offer.ID != p.ID) {
				l.control = &Packet{ID: p.ID, Op: "cancel"}
			}
			return
		}
		h.serial++
		h.active = &job{offer: *p, incoming: true, peers: map[*Link]*stream{l: {last: time.Now()}}}
		return
	}
	if j == nil || p.ID != j.offer.ID {
		return
	}
	s := j.peers[l]
	if s == nil {
		return
	}
	switch {
	case p.Op == "cancel":
		l.control = nil
		h.finish(l, "Declined or cancelled", false)
	case p.Op == "accept" && s.phase == "waiting" && l.control == nil:
		s.phase = "sending"
		s.last = time.Now()
	case p.Op == "done" && s.phase == "ack":
		h.finish(l, "Complete", true)
	case p.Op == "data" && s.phase == "receiving" && l.control == nil:
		if p.Offset != s.offset || len(p.Data) != min(Chunk, j.offer.Size-s.offset) {
			h.stop(l, "Invalid chunk")
			return
		}
		j.data = append(j.data, p.Data...)
		s.offset += len(p.Data)
		s.last = time.Now()
		if s.offset != j.offer.Size {
			return
		}
		// All chunks are now in hand. Commit locally without holding the hub
		// lock. This link is the only packet reader and owns finalization.
		s.phase = "saving"
		h.mu.Unlock()
		valid := fmt.Sprintf("%x", sha256.Sum256(j.data)) == j.offer.Digest
		var path string
		var e error
		if valid {
			path, e = save(h.dir, j.offer.Name, j.data)
		}
		h.mu.Lock()
		if h.active != j || j.peers[l] != s {
			return
		}
		if !valid {
			h.stop(l, "Checksum mismatch")
			return
		}

		if e != nil {
			h.stop(l, "Could not save file")
			return
		}
		h.saved = path
		l.control = &Packet{ID: p.ID, Op: "done"}
		h.finish(l, "Saved: "+displayPath(path)+"   /view for images", true)
	default:
		h.stop(l, "Invalid file packet")
	}
}
func (l *Link) Receiving() bool {
	h := l.h
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active != nil && h.active.incoming && h.active.confirmed && h.active.peers[l] != nil
}
