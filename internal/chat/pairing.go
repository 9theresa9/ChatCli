package chat

import (
	"crypto/sha256"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	"strings"
	"time"
)

func Fingerprint(id string) string {
	// Hash the exact canonical, case-sensitive Peer ID text displayed by /status.
	sum := sha256.Sum256([]byte(id))
	var parts []string
	for i := 0; i < len(sum); i += 4 {
		parts = append(parts, fmt.Sprintf("%X", sum[i:i+4]))
	}
	return strings.Join(parts[:4], " ") + "\n" + strings.Join(parts[4:], " ")
}

func Nickname(id string) string {
	names := []string{"Pip", "Fawn", "Bear", "Whale", "Bunny", "Kit", "Fin", "Wren", "Lamb", "Fox"}
	return names[int(id[len(id)-1])%len(names)] + "-" + id[len(id)-4:]
}

// First pairing requires a fresh selection. Only previously verified devices reconnect.
// A hint never writes to disk. Only a verified Noise peer that also completes
// the encrypted application hello can commit the selected identity.
func (n *Client) Authorize(c network.Candidate, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.guided || n.active != nil || !c.Valid(now) || c.ID == n.Self() {
		return false
	}
	p := n.Snapshot()
	if _, ok := p.Friends[c.ID]; !ok && len(p.Friends) >= 10 {
		return false
	}
	c.Expires = now.Add(time.Minute)
	n.permit = c
	return true
}

func (n *Client) CancelPair() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.active != nil {
		n.active.Close()
		return false
	}
	n.permit = network.Candidate{}
	return true
}

func (n *Client) approvedLocked(id string) bool {
	if n.guided {
		if n.wifiPausedLocked() {
			return false
		}
		return n.known[id] || id != "" && n.permit.ID == id && n.permit.Valid(time.Now())
	}
	_, ok := n.Snapshot().Friends[id]
	return ok
}

func (n *Client) approved(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.approvedLocked(id)
}

func (n *Client) activate(s *session, selection uint64) bool {
	var stopped privateDiscovery
	n.mu.Lock()
	defer func() {
		n.mu.Unlock()
		if stopped != nil {
			stopped.Close()
		}
	}()
	select {
	case <-n.ctx.Done():
		return false
	default:
	}
	if n.sessions[s.id] != nil || n.active != nil && n.vault == nil || !n.approvedLocked(s.id) {
		return false
	}
	explicit := n.permit.ID == s.id
	if n.guided && explicit {
		p := n.Snapshot()
		if _, exists := p.Friends[s.id]; !exists {
			if len(p.Friends) >= 10 {
				return false
			}
			p.Friends[s.id] = identity.Contact{Alias: Nickname(s.id), Color: s.color}
			if !n.devices.Save(p) {
				n.permit = network.Candidate{}
				return false
			}
		}
		n.permit = network.Candidate{}
	}
	if n.radar != nil && n.vault == nil {
		stopped, n.radar = n.radar, nil
	}
	if e := n.remember(s.id, true); e != nil {
		return false
	}
	if n.sessions == nil {
		n.sessions = make(map[string]*session)
	}
	if network.SupportsFiles(s.Conn) {
		hub := n.Files
		if n.vault != nil {
			hub = n.boxes[s.id]
		}
		s.files = hub.Attach(s.id)
	}
	n.sessions[s.id] = s
	// Only the latest manual /connect may change the selected chat. Zero
	// marks incoming and guided links, which have no manual dial request.
	manual := selection != 0 && selection == n.focusVersion
	firstIncoming := selection == 0 && !n.guided && n.focus == ""
	if explicit || n.focus == s.id || manual || firstIncoming {
		n.focus = s.id
		n.active = s
	}
	n.revision.Add(1)
	return true
}

// TryPair is called by the UI timer. Exactly one peer dials. Its address
// comes from the confirmed snapshot, never a refreshed row number.
func (n *Client) TryPair(now time.Time) {
	n.mu.Lock()
	c := n.permit
	can := c.Valid(now) && n.Self() < c.ID && !n.dialing[c.ID] && n.active == nil
	n.mu.Unlock()
	if can {
		n.Connect(c.Addr)
	}
}
