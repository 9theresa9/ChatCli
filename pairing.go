package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

func fingerprint(id string) string {
	// Hash the exact canonical, case-sensitive Peer ID text displayed by /status.
	sum := sha256.Sum256([]byte(id))
	var parts []string
	for i := 0; i < len(sum); i += 4 {
		parts = append(parts, fmt.Sprintf("%X", sum[i:i+4]))
	}
	return strings.Join(parts[:4], " ") + "\n" + strings.Join(parts[4:], " ")
}
func nickname(id string) string {
	names := []string{"小橙", "小鹿", "小熊", "小鲸", "小兔", "小猫", "小鱼", "小鸟", "小羊", "小狐"}
	return names[int(id[len(id)-1])%len(names)] + "-" + id[len(id)-4:]
}

// Guided pairing requires an explicit, fresh selection even for saved friends.
// A hint never writes to disk. Only a verified Noise peer that also completes
// the encrypted application hello can commit the selected identity.
func (n *node) authorize(c candidate, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.guided || n.active != nil || !c.valid(now) || c.id == n.self.String() {
		return false
	}
	p := n.snapshot()
	if _, ok := p.Friends[c.id]; !ok && len(p.Friends) >= 10 {
		return false
	}
	c.expires = now.Add(time.Minute)
	n.permit = c
	return true
}
func (n *node) cancelPair() {
	n.mu.Lock()
	n.permit = candidate{}
	n.mu.Unlock()
}
func (n *node) approvedLocked(id string) bool {
	if n.guided {
		return id != "" && n.permit.id == id && n.permit.valid(time.Now())
	}
	_, ok := n.snapshot().Friends[id]
	return ok
}
func (n *node) approved(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.approvedLocked(id)
}
func (n *node) activate(s *session) bool {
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
		p := n.snapshot()
		if _, exists := p.Friends[s.id]; !exists {
			if len(p.Friends) >= 10 {
				return false
			}
			p.Friends[s.id] = contact{nickname(s.id), s.color}
			if !n.save(p) {
				n.permit = candidate{}
				return false
			}
		}
		n.permit = candidate{}
	}
	n.active = s
	return true
}
