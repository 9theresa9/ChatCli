package chat

import (
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/libp2p/go-libp2p/core/peer"
)

func (n *Client) Trust(idText, alias string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.guided || !textsafe.Printable(alias, 24) {
		return "Invalid alias"
	}
	p := n.Snapshot()
	id, err := peer.Decode(idText)
	if err != nil || id == n.devices.Self || id.String() != idText {
		return "Invalid peer ID"
	}
	k := id.String()
	old, exists := p.Friends[k]
	if !exists {
		if len(p.Friends) >= 10 {
			return "Book full"
		}
		old.Color = len(p.Friends) + 1
	}
	old.Alias = alias
	p.Friends[k] = old
	if !n.devices.Save(p) {
		return "Save failed"
	}
	return "Trusted " + k
}

func (n *Client) Forget(id string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if e := n.forgetPrivate(id); e != nil {
		return "Cannot revoke. Check storage."
	}
	p := n.Snapshot()
	delete(p.Friends, id)
	if !n.devices.Save(p) {
		return "Save failed"
	}
	if n.permit.ID == id {
		n.permit = network.Candidate{}
	}
	if n.active != nil && n.active.id == id {
		n.active.Close()
	}
	return "Removed"
}

func (n *Client) SetColor(i int) bool {
	if i < 1 || i > 10 {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.Snapshot()
	if p.Color == i {
		return true
	}
	p.Color = i
	return n.devices.Save(p)
}

func (n *Client) Sender(id string, color int) (string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.Snapshot()
	f, ok := p.Friends[id]
	if !ok {
		return "", false
	}
	if f.Color != color {
		f.Color = color
		p.Friends[id] = f
		n.devices.Save(p)
	}
	return f.Alias, true
}
