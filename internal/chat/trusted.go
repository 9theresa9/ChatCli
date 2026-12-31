package chat

import (
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
)

const remembered = "private/trusted-wifi/v1"

func (n *Client) RememberWiFi(enable bool) string {
	if n.vault == nil {
		return "Unlock private chats first."
	}
	if !enable {
		if n.vault.Update(func(t *history.Tx) error { return t.Remove(remembered) }) != nil {
			return "Cannot remove network permission."
		}
		n.radar.Revoke()
		if n.WiFiPaused() {
			n.pauseWiFi()
		}
		return "Auto-connect off. Use /home then /lock before choosing Wi-Fi again."
	}
	if !n.lan || n.radar == nil || n.WiFiPaused() {
		return "Choose Wi-Fi with /wifi first."
	}
	id := n.adapter.NetworkID()
	if id == "" {
		return "Cannot identify a protected Wi-Fi network. Auto-connect unavailable."
	}
	if n.vault.Update(func(t *history.Tx) error { return t.Put(remembered, id) }) != nil {
		return "Cannot save network permission."
	}
	n.radar.Guard(id)
	return "Wi-Fi remembered. Unlock to reconnect. /remember off to revoke."
}
func (n *Client) restoreNetwork(join func(*Client, string) error) {
	var id string
	if n.vault.View(func(t *history.Tx) error { _, err := t.Get(remembered, &id); return err }) != nil || id == "" {
		return
	}
	if join(n, id) != nil {
		n.emit(Event{Kind: Notice, Text: "Trusted Wi-Fi unavailable. Staying local."})
	}
}

func (n *Client) joinTrusted(id string) error {
	a, ok := network.TrustedAdapter(id)
	if !ok {
		return denied
	}
	return n.startDiscovery(a, a.IP.String(), id)
}
func (n *Client) WiFiPaused() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.radar.Paused()
}

func (n *Client) pauseWiFi() {
	n.mu.Lock()
	n.ln.Close()
	for _, s := range n.sessions {
		s.Close()
	}
	n.permit = network.Candidate{}
	n.mu.Unlock()
	n.revision.Add(1)
}
