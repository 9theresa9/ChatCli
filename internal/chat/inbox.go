package chat

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"maps"
	"net"
	"sort"
	"time"
)

type Conversation struct {
	Pinned, Muted      bool
	Preview            string
	FirstUnread        int
	ID, Name           string
	Updated            int64
	Online, Invitation bool
	Unread             int
}

func (n *Client) Focus() string    { n.mu.Lock(); defer n.mu.Unlock(); return n.focus }
func (n *Client) Revision() uint64 { return n.revision.Load() }
func (n *Client) Persistent() bool { return n.vault != nil }
func (n *Client) Recent(limit int) []DirectRow {
	rows, _ := n.directHistory(n.Focus(), 0, limit)
	return rows
}
func (n *Client) History(end, limit int) ([]DirectRow, error) {
	return n.directHistory(n.Focus(), end, limit)
}
func (n *Client) SelectPeer(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if id != "" && !n.known[id] {
		return false
	}
	n.focusVersion++
	n.focus = id
	n.active = n.sessions[id]
	n.revision.Add(1)
	return true
}
func (n *Client) Transfers() *transfer.Hub {
	n.mu.Lock()
	defer n.mu.Unlock()
	if h := n.boxes[n.focus]; h != nil {
		return h
	}
	return n.Files
}

// Called only under the client lock, after Noise, or while initializing.
func (n *Client) remember(id string, connected bool) error {
	if n.vault == nil {
		return nil
	}
	var log directLog
	key := "log/" + id
	if connected {
		e := n.vault.Update(func(tx *history.Tx) error {
			if _, e := tx.Get(key, &log); e != nil {
				return e
			}
			if log.Verified {
				return nil
			}
			log.Verified = true
			log.Updated = time.Now().UnixMilli()
			return tx.Put(key, log)
		})
		if e != nil {
			return e
		}
	} else if e := n.vault.View(func(tx *history.Tx) error { _, e := tx.Get(key, &log); return e }); e != nil {
		return e
	}
	if log.Verified {
		n.known[id] = true
		if n.boxes[id] == nil {
			h := transfer.Archived(n.dir, n.vault, false)
			if e := h.Focus(id); e != nil {
				delete(n.known, id)
				return e
			}
			h.TrackInvitations(&n.revision)
			n.boxes[id] = h
		}
	}
	return nil
}
func (n *Client) Chats() []Conversation {
	if n.vault == nil {
		return nil
	}
	n.mu.Lock()
	boxes := maps.Clone(n.boxes)
	online := make(map[string]bool, len(n.sessions))
	for id := range n.sessions {
		online[id] = true
	}
	n.mu.Unlock()
	var rows []Conversation
	e := n.vault.View(func(tx *history.Tx) error {
		for id := range boxes {
			var l directLog
			if ok, e := tx.Get("log/"+id, &l); e != nil || !ok || !l.Verified {
				return denied
			}
			name := l.Name
			if name == "" {
				name = Nickname(id)
			}
			preview := ""
			for i := l.Count; i > max(0, l.Count-16); i-- {
				row, err := readDirect(tx, id, i)
				if err != nil {
					preview = "[unavailable]"
					break
				}
				if err = n.displayDirect(tx, id, &row); err != nil {
					preview = "[unavailable]"
					break
				}
				if !row.Hidden && !row.Deleted {
					preview = snippet(row.Text, 42)
					break
				}
			}
			rows = append(rows, Conversation{ID: id, Pinned: l.Pinned, Muted: l.Muted, FirstUnread: l.FirstUnread, Preview: preview, Name: name, Updated: l.Updated, Online: online[id], Unread: l.Unread})
		}
		return nil
	})
	if e != nil {
		return nil
	}
	for i := range rows {
		rows[i].Invitation = boxes[rows[i].ID].Incoming()
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Pinned != rows[j].Pinned {
			return rows[i].Pinned
		}
		if rows[i].Updated == rows[j].Updated {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Updated > rows[j].Updated
	})
	return rows
}

// Background dialing uses only the user-selected adapter. A beacon never
// adds a contact or changes its name or authorization.
func (n *Client) reconnect() {
	defer n.workers.Done()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-n.ctx.Done():
			return
		case now := <-tick.C:
			nearby, failed := n.Nearby(now)
			if failed && n.WiFiPaused() {
				n.pauseWiFi()
				n.emit(Event{Kind: Notice, Text: "Wi-Fi paused. Lock and choose the network again."})
				return
			}
			for _, c := range nearby {
				if n.Self() >= c.ID || !c.Valid(now) {
					continue
				}
				endpoint, want, e := network.Target(c.Addr, n.LAN())
				if e != nil || want.String() != c.ID {
					continue
				}
				n.mu.Lock()
				if n.ctx.Err() == nil && !n.wifiPausedLocked() && n.known[c.ID] && n.sessions[c.ID] == nil && !n.dialing[c.ID] {
					select {
					case n.slots <- struct{}{}:
						n.dialing[c.ID] = true
						local := &net.TCPAddr{IP: n.ln.Addr().(*net.TCPAddr).IP}
						n.workers.Go(func() {
							defer func() { n.mu.Lock(); delete(n.dialing, c.ID); n.mu.Unlock() }()
							n.run(nil, endpoint, want, local, 0)
						})
					default:
					}
				}
				n.mu.Unlock()
			}
		}
	}
}
func (n *Client) forgetPrivate(id string) error {
	if n.vault == nil {
		return nil
	}
	n.office.mu.Lock()
	defer n.office.mu.Unlock()
	if e := n.vault.Update(func(tx *history.Tx) error {
		var l directLog
		ok, e := tx.Get("log/"+id, &l)
		if e != nil || !ok {
			return e
		}
		if e := forgetSchedule(tx, id); e != nil {
			return e
		}
		if e := tx.Remove("draft/" + id); e != nil {
			return e
		}
		if e := mailbox.Forget(tx, id); e != nil {
			return e
		}
		for partner, sub := range n.office.subs {
			if partner == id || sub.uses(id) {
				if e := tx.Remove(relayKey + partner); e != nil {
					return e
				}
			}
		}
		if e := transfer.Forget(tx, id); e != nil {
			return e
		}
		if e := tx.Remove("device/" + id); e != nil {
			return e
		}
		l.Verified = false
		l.Out.Head = l.Out.Tail
		l.Reads.Head = l.Reads.Tail
		return tx.Put("log/"+id, l)
	}); e != nil {
		return e
	}
	for partner, sub := range n.office.subs {
		if partner == id || sub.uses(id) {
			n.office.replace(partner, consent{})
			n.boxes[partner].ClearMailPreview()
		}
	}
	delete(n.known, id)
	delete(n.boxes, id)
	if c := n.sessions[id]; c != nil {
		c.Close()
	}
	if n.focus == id {
		n.active = nil
		n.focus = ""
	}
	n.revision.Add(1)
	return nil
}

func (n *Client) SetName(name string) {
	if !validLabel(name) {
		return
	}
	n.mu.Lock()
	n.name = name
	n.mu.Unlock()
}

// EnableWiFi upgrades an unlocked contacts session without retaining the
// passphrase. Only the UI owner can change the listener. An active connection
// prevents the switch, and failure leaves the original listener intact.
func (n *Client) EnableWiFi(a network.Adapter) error {
	if !a.IsLAN() {
		return fmt.Errorf("Choose a local network adapter")
	}
	return n.startDiscovery(a, a.IP.String(), "")
}
func (n *Client) startDiscovery(a network.Adapter, ip, trusted string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.guided || n.vault == nil || n.lan || n.radar != nil || len(n.slots) != 0 {
		return fmt.Errorf("Cannot change networks while busy")
	}
	select {
	case <-n.ctx.Done():
		return denied
	default:
	}
	ln, e := network.Listen(ip, n.port)
	if e != nil {
		return fmt.Errorf("Cannot listen on this adapter. Choose another network.")
	}
	var radar privateDiscovery
	port := ln.Addr().(*net.TCPAddr).Port
	if trusted != "" {
		radar, e = network.DiscoverTrusted(a, n.Self(), port, n.Snapshot().Color, trusted)
	} else {
		radar, e = network.Discover(a, n.Self(), port, n.Snapshot().Color)
	}
	if e != nil {
		ln.Close()
		return fmt.Errorf("Wi-Fi discovery failed. Check this adapter.")
	}
	old := n.ln
	n.ln, n.radar, n.adapter, n.lan = ln, radar, a, a.IP != nil
	old.Close()
	n.workers.Add(1)
	go n.reconnect()
	n.startAccept(ln, n.lan)
	return nil
}
