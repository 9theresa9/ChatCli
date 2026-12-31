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

// Guided pairing requires an explicit, fresh selection even for saved friends.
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
		return id != "" && n.permit.ID == id && n.permit.Valid(time.Now())
	}
	_, ok := n.Snapshot().Friends[id]
	return ok
}

func (n *Client) approved(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.approvedLocked(id)
}

func (n *Client) activate(s *session) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	select {
	case <-n.done:
		return false
	default:
	}
	if n.active != nil || !n.approvedLocked(s.id) {
		return false
	}
	if n.guided {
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
	if n.radar != nil {
		n.radar.Close()
	}
	n.active = s
	return true
}

// TryPair is called by the UI timer. Exactly one peer dials. Its address
// comes from the confirmed snapshot, never a refreshed row number.
func (n *Client) TryPair(now time.Time) {
	n.mu.Lock()
	c := n.permit
	can := c.Valid(now) && n.Self() < c.ID && len(n.slots) == 0 && n.active == nil
	n.mu.Unlock()
	if can {
		n.Connect(c.Addr)
	}
}
