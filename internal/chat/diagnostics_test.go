package chat

import (
	"strings"
	"testing"
)

func TestDeliveryDiagnostics(t *testing.T) {
	c := mailNode(t, t.TempDir(), "me")
	peer := mailNode(t, t.TempDir(), "other")
	linkMail(t, c, peer)
	peer.Close()
	eventuallyRoom(t, func() bool { return !c.connected(peer.Self()) })
	if err := c.Send("not for diagnostics"); err != "" {
		t.Fatal(err)
	}
	got := c.Diagnostics()
	if !strings.Contains(got, "1 pending deliveries") || strings.Contains(got, "not for diagnostics") || strings.Contains(got, peer.Self()) {
		t.Fatal(got)
	}
}
