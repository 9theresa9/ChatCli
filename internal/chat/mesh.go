package chat

import (
	"bytes"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"maps"
	"net"
	"slices"
	"sort"
	"time"

	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/libp2p/go-libp2p/core/peer"
)

type RoomView struct {
	Name, Owner, Self, Problem string
	Members                    []Participant
	Nearby                     []network.Candidate
	Posts                      []Post
	Total                      int
	Pending                    string
}
type Participant struct {
	Alias  string
	Admin  bool
	ID     string
	Color  int
	Online bool
}

func (r *Room) View(end int) RoomView { return r.ViewFrom(0, end) }

// ViewFrom limits only the UI snapshot. Sync and replay checks use absolute
// positions independently. Never decode more than one display window.
func (r *Room) ViewFrom(first, end int) RoomView {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return RoomView{}
	}
	l := r.meta.List
	v := RoomView{Name: l.Name, Owner: l.Owner, Self: r.self, Problem: r.problem, Total: r.store.Count()}
	if time.Now().Before(r.until) {
		v.Pending = r.permit
	}
	for id, m := range l.Members {
		if id == r.self {
			m.Color = r.meta.Color
		} else if r.colors[id] != 0 {
			m.Color = r.colors[id]
		}
		v.Members = append(v.Members, Participant{ID: id, Color: m.Color, Online: id == r.self || r.peers[id] != nil, Alias: r.meta.Aliases[id], Admin: id != l.Owner && r.moderator(id) != ""})
	}
	sort.Slice(v.Members, func(i, j int) bool { return v.Members[i].ID < v.Members[j].ID })
	if r.radar != nil {
		items, failed := r.radar.List(time.Now())
		if failed {
			v.Problem = "Discovery stopped. Reopen the room."
		}
		for _, d := range items {
			if !l.allows(d.ID, l.Version) {
				v.Nearby = append(v.Nearby, d)
			}
		}
	}
	if end <= 0 || end > r.store.Count() {
		end = r.store.Count()
	}
	first = max(0, min(first, end), end-100)
	if r.damaged {
		return v
	}
	if first != r.windowStart || end != first+len(r.window) {
		old := r.window
		next := make([]Post, 0, end-first)
		for i := first; i < end; i++ {
			if n := i - r.windowStart; n >= 0 && n < len(old) {
				next = append(next, old[n])
				continue
			}
			p, e := r.read(i)
			if e != nil {
				r.corrupt()
				v.Problem = r.problem
				return v
			}
			if r.decorate(&p, i+1) != nil {
				r.corrupt()
				v.Problem = r.problem
				return v
			}
			p.Signature = nil
			next = append(next, p)
		}
		r.windowStart = first
		r.window = next
	}
	v.Posts = slices.DeleteFunc(slices.Clone(r.window), func(p Post) bool { return p.Deleted || p.Hidden })
	return v
}

// Confirm pins a single identity for one minute. Only a joining device
// initiates enrollment. Existing members cannot authorize a third party.
func (r *Room) Confirm(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return false
	}
	l := r.meta.List
	if id == "" {
		r.permit = ""
		return true
	}
	if !validID(id) || id == r.self || len(l.Members) >= RoomLimit || l.allows(id, l.Version) || l.Group != "" && l.Owner != r.self {
		return false
	}
	r.permit = id
	r.until = time.Now().Add(time.Minute)
	return true
}
func (r *Room) Start(a network.Adapter) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.listener != nil {
		return denied
	}
	ip := "127.0.0.1"
	if a.IP != nil {
		ip = a.IP.String()
	}
	ln, e := network.Listen(ip, 0)
	if e != nil {
		return e
	}
	radar, e := network.DiscoverRoom(a, r.self, ln.Addr().(*net.TCPAddr).Port, r.meta.Color)
	if e != nil {
		ln.Close()
		return e
	}
	r.adapter = a
	r.listener = ln
	r.radar = radar
	r.wg.Add(2)
	go r.acceptRoom()
	go r.seek(radar)
	return nil
}
func (r *Room) Close() error {
	r.closeOnce.Do(r.shutdown)
	return r.closeErr
}
func (r *Room) shutdown() {
	r.mu.Lock()
	r.cancel()
	r.permit = ""
	radar := r.radar
	r.radar = nil
	if r.listener != nil {
		r.listener.Close()
	}
	for _, c := range r.peers {
		c.Close()
	}
	r.mu.Unlock()
	if radar != nil {
		radar.Close()
	}
	r.wg.Wait()
	r.mu.Lock()
	clear(r.meta.Key)
	r.key = nil
	r.window = nil
	r.transport = nil
	r.meta = roomMeta{}
	r.mu.Unlock()
	r.closeErr = r.store.Close()
}
func (r *Room) acceptRoom() {
	defer r.wg.Done()
	for {
		c, e := r.listener.Accept()
		if e != nil {
			return
		}
		if !r.adapter.Accepts(c.RemoteAddr().(*net.TCPAddr).IP) {
			c.Close()
			continue
		}
		select {
		case r.slots <- struct{}{}:
			r.wg.Add(1)
			go r.link(c, "", "")
		default:
			c.Close()
		}
	}
}
func (r *Room) seek(radar discovery) {
	defer r.wg.Done()
	attempt := 0
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case now := <-tick.C:
			attempt++
			items, _ := radar.List(now)
			r.mu.Lock()
			if r.ctx.Err() != nil {
				r.mu.Unlock()
				return
			}
			for _, d := range items {
				l := r.meta.List
				join := l.Group == "" && d.ID == r.permit && now.Before(r.until)
				if !join && (!l.allows(d.ID, l.Version) || r.self > d.ID && attempt%5 != 0) || r.peers[d.ID] != nil || r.dialing[d.ID] {
					continue
				}
				addr, id, e := network.Target(d.Addr, true)
				if e != nil || id.String() != d.ID {
					continue
				}
				select {
				case r.slots <- struct{}{}:
					r.dialing[d.ID] = true
					r.wg.Add(1)
					go r.link(nil, addr, id)
				default:
				}
			}
			r.mu.Unlock()
		}
	}
}

type greeting struct {
	Protocol, Group string
	Color           int
	Proof           *roster
	Resume          int
}

const groupProtocol = "ChatCli/room/1"

func (r *Room) authorized(id string) bool {
	l := r.meta.List
	return !r.damaged && (l.allows(id, l.Version) || id == r.permit && time.Now().Before(r.until))
}
func (r *Room) offer(id string, first bool, g greeting) (roster, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	if !r.authorized(id) || g.Protocol != groupProtocol || g.Color < 1 || g.Color > 10 {
		return roster{}, false
	}
	if l.Group == "" {
		return roster{}, first && g.Group != ""
	}
	if g.Group == "" {
		if first || l.Owner != r.self {
			return roster{}, false
		}
		if !l.allows(id, l.Version) {
			if len(l.Members) >= RoomLimit {
				return roster{}, false
			}
			l.Members = maps.Clone(l.Members)
			l.Members[id] = member{l.Version + 1, g.Color}
			if r.sign(l) != nil {
				r.problem = "Could not save approval"
				return roster{}, false
			}
			r.permit = ""
		}
	} else if l.Group != g.Group || !l.allows(id, l.Version) {
		return roster{}, false
	}
	return r.meta.List, true
}

func (r *Room) attach(id string, c net.Conn, remote roster, joiner bool, color int) (roster, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.ctx.Done():
		return roster{}, false
	default:
	}
	l := r.meta.List
	if !r.authorized(id) || r.peers[id] != nil {
		return roster{}, false
	}
	if !joiner {
		if !remote.valid() || !remote.allows(id, remote.Version) || !remote.allows(r.self, remote.Version) {
			return roster{}, false
		}
		if l.Group == "" {
			if remote.Owner != id {
				return roster{}, false
			}
		} else if remote.Group != l.Group || remote.Owner != l.Owner || remote.Version == l.Version && !bytes.Equal(remote.Signature, l.Signature) {
			return roster{}, false
		}
		if remote.Version > l.Version {
			if r.save(remote) != nil {
				r.problem = "Could not save members"
				return roster{}, false
			}
			r.permit = ""
		}
	}
	l = r.meta.List
	if !l.allows(id, l.Version) || !l.allows(r.self, l.Version) {
		return roster{}, false
	}
	r.peers[id] = c
	r.colors[id] = color
	return l, true
}
func (r *Room) link(raw net.Conn, addr string, want peer.ID) {
	defer r.wg.Done()
	defer func() { <-r.slots }()
	first := raw == nil
	if first {
		defer func() { r.mu.Lock(); delete(r.dialing, want.String()); r.mu.Unlock() }()
	}
	c, id, e := r.transport.Authenticate(r.ctx, raw, addr, want, &net.TCPAddr{IP: r.adapter.IP})
	if e != nil {
		return
	}
	defer c.Close()
	r.mu.Lock()
	allowed := r.authorized(id) && r.peers[id] == nil
	l := r.meta.List
	me := greeting{Protocol: groupProtocol, Group: l.Group, Color: r.meta.Color, Resume: r.meta.Received[id]}
	if first && l.allows(id, l.Version) {
		me.Proof = &l
	}
	learn := !first && !r.authorized(id) && l.Group != ""
	r.mu.Unlock()
	var g greeting
	// A member offline during admission may not recognize the caller yet.
	// Reply only with a generic challenge. Never send local membership or posts.
	if learn {
		if network.Round(c, false, greeting{Protocol: "ChatCli/proof/1"}, &g) == nil && g.Protocol == groupProtocol && g.Proof != nil {
			r.learn(id, *g.Proof)
		}
		return
	}
	if !allowed || network.Round(c, first, me, &g) != nil {
		return
	}
	list, ok := r.offer(id, first, g)
	if !ok {
		return
	}
	var other roster
	if network.Round(c, first, list, &other) != nil {
		return
	}
	list, ok = r.attach(id, c, other, g.Group == "", g.Color)
	if !ok {
		return
	}
	defer func() {
		r.mu.Lock()
		if r.peers[id] == c {
			delete(r.peers, id)
		}
		r.mu.Unlock()
	}()
	// A single outstanding page per link is the bounded send queue. A new
	// roster invalidates this session. Reconnect before sending more history.
	r.mu.Lock()
	cursor := g.Resume
	if cursor < 0 || cursor > r.store.Count() {
		cursor = 0
	}
	r.mu.Unlock()
	var files *transfer.Link
	if network.SupportsFiles(c) {
		files = r.Files.AttachAt(id, list.Version)
		defer files.Close()
	}
	ack := me.Resume
	// The initial ACK reports what was requested, even if our log rolled back.
	expected := g.Resume
	var mirror *mirrorPage
	var ackReceipt *receipt
	var lastGrant *roomGrant
	for {
		page, ok := r.page(c, id, list.Version, cursor, ack)
		if !ok {
			return
		}
		if e := r.store.View(func(tx *history.Tx) error {
			var err error
			page.Mirror, err = mirrorOut(tx, roomLink(id, list), mirror, nil)
			if m := page.Mirror; m != nil && m.Index != 0 && !list.allows(id, m.Ref.Version) {
				m.Ref = syncRef{}
				m.Skip = true
			}
			return err
		}); e != nil {
			return
		}
		if page.Grant == lastGrant {
			page.Grant = nil
		} else {
			lastGrant = page.Grant
		}
		page.ReceiptAck = ackReceipt
		if files != nil {
			page.File = files.Next()
		}
		var incoming roomPage
		if network.Round(c, first, page, &incoming) != nil || incoming.Ack != expected || !r.ingest(c, id, list.Version, incoming) {
			return
		}
		// ingest validated this page under the room lock. The file belongs
		// to that authenticated link only. Do not hold the lock across disk I/O.
		if files != nil && incoming.File != nil {
			files.Receive(incoming.File)
		}
		mirror = incoming.Mirror
		ackReceipt = incoming.Receipt
		advanced := page.Mirror != nil && page.Mirror.Index != 0 || mirror != nil && mirror.Index != 0 || page.Receipt != nil || incoming.Receipt != nil || page.Next != cursor || incoming.Next != ack
		cursor = page.Next
		expected = cursor
		ack = incoming.Next
		delay := 400 * time.Millisecond
		if len(page.Posts) > 0 || len(incoming.Posts) > 0 || advanced {
			delay = 8 * time.Millisecond
		}
		// Each data round already waits for the remote response. Keep
		// heartbeat pacing for idle links, including unsolicited packets.
		// A full page is already paced by a round trip and durable ingest.
		// Keep the same page, byte and verification budgets during catch-up.
		if len(page.Posts) == roomBatch || len(incoming.Posts) == roomBatch && incoming.Next > page.Ack || page.File != nil || (incoming.File != nil && files != nil && files.Receiving()) {
			delay = 2 * time.Millisecond
		}
		select {
		case <-r.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

const roomBatch = 4

type roomPage struct {
	Grant               *roomGrant       `json:",omitempty"`
	Mirror              *mirrorPage      `json:",omitempty"`
	Receipt, ReceiptAck *receipt         `json:",omitempty"`
	File                *transfer.Packet `json:",omitempty"`
	Version             uint64
	Next, Ack           int
	Posts               []Post
}

func (r *Room) page(c net.Conn, id string, v uint64, cursor, ack int) (roomPage, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	if r.damaged || cursor < 0 || cursor > r.store.Count() || r.peers[id] != c || v != l.Version || !l.allows(id, v) {
		return roomPage{}, false
	}
	p := roomPage{Version: v, Ack: ack, Next: cursor, Grant: r.meta.Grant}
	if e := r.store.View(func(tx *history.Tx) error { _, m, e := frontReceipt(tx, r.receiptKey(id)); p.Receipt = m; return e }); e != nil {
		r.corrupt()
		return roomPage{}, false
	}
	budget := 39000
	if p.Grant != nil {
		budget -= 1024 // At most nine IDs plus roster digest and signature.
	}
	for p.Next < r.store.Count() && len(p.Posts) < roomBatch && p.Next-cursor < 256 {
		m, e := r.read(p.Next)
		if e != nil {
			r.corrupt()
			return roomPage{}, false
		}
		p.Next++
		if !m.Deleted && m.Author != id && l.allows(id, m.Version) && l.allows(m.Author, m.Version) {
			// Leave space for a file chunk even when JSON expands HTML characters.
			// Printable UTF-8 expands by at most 6x. Skip serialization when
			// even the worst case fits. Reserve space for the signed envelope.
			cost := 512 + 6*len(m.Text)
			if cost > budget {
				cost = len(encoded(m)) + 1
			}
			if cost > budget {
				p.Next--
				break
			}
			budget -= cost
			p.Posts = append(p.Posts, m)
		}
	}
	return p, true
}
func (r *Room) ingest(c net.Conn, id string, v uint64, p roomPage) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	if r.damaged || p.Next < 0 || len(p.Posts) > roomBatch || r.peers[id] != c || v != l.Version || v != p.Version || !l.allows(id, v) {
		return false
	}
	if err := r.acceptGrant(p.Grant); err != nil {
		return false
	}
	for _, m := range p.Posts {
		if !l.allows(id, m.Version) || r.record(m) != nil {
			return false
		}
	}
	if e := r.acceptRemoval(id, p.Mirror); e != nil {
		return false
	}
	if e := r.applyReceipts(id, p); e != nil {
		return false
	}
	if m := p.Receipt; m != nil {
		// Only this sender's visible counters changed. Keep the verified window.
		for i := range r.window {
			row := &r.window[i]
			if row.Author == r.self && row.Seq == m.Seq {
				if e := r.counters(row); e != nil {
					r.corrupt()
					return false
				}
				break
			}
		}
	}
	// Advance only after all posts are durable. A crash before checkpoint
	// merely replays the last page; stable signed IDs make it idempotent.
	if r.meta.Received[id] != p.Next {
		if r.meta.Received == nil {
			r.meta.Received = make(map[string]int)
		}
		r.meta.Received[id] = p.Next
		if r.save(l) != nil {
			r.problem = "Could not save sync progress"
			return false
		}
	}
	return true
}

func (r *Room) learn(id string, next roster) {
	if !next.valid() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.meta.List
	if next.Group != old.Group || next.Owner != old.Owner || next.Version <= old.Version || !next.allows(id, next.Version) || !next.allows(r.self, next.Version) {
		return
	}
	if r.save(next) != nil {
		r.problem = "Could not update members"
	}
}

func (r *Room) Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return 0
	}
	return r.store.Count()
}
