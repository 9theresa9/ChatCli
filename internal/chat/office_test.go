package chat

import (
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

func TestExplicitMailbox(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "Alice"), mailNode(t, db, "Bob")
	id := b.Self()
	var contacted atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contacted.Store(true)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	a.office.roots, b.office.roots = roots, roots
	args := []string{"on", server.URL}
	if !strings.Contains(a.Mailbox(args), "verified") {
		t.Fatal("stranger")
	}
	linkMail(t, a, b)
	if !strings.Contains(a.Mailbox([]string{"on", "http://127.0.0.1"}), "https://") {
		t.Fatal("downgrade")
	}
	if !strings.Contains(a.Mailbox(args), "requested") {
		t.Fatal("consent")
	}
	time.Sleep(450 * time.Millisecond)
	if !strings.Contains(a.Mailbox(nil), "Waiting") || b.office.advertise(a.Self()) != nil {
		t.Fatal("one-sided opt in")
	}
	if !strings.Contains(b.Mailbox(args), "requested") {
		t.Fatal("second consent")
	}
	eventuallyRoom(t, func() bool {
		a.office.mu.Lock()
		defer a.office.mu.Unlock()
		b.office.mu.Lock()
		defer b.office.mu.Unlock()
		return a.office.subs[id].Ready && b.office.subs[a.Self()].Ready
	})
	b.Close()
	waitIdle(t, a)
	if a.Send("offline remains pending") != "" {
		t.Fatal("send")
	}
	eventuallyRoom(t, func() bool { return strings.Contains(a.Mailbox(nil), "failed") })
	if !contacted.Load() || a.Recent(1)[0].State != "Pending" {
		t.Fatal("false queued")
	}
	if !strings.Contains(a.Mailbox([]string{"off"}), "off") {
		t.Fatal("off")
	}
	a.Close()
	a = mailNode(t, da, "Alice")
	if a.office.advertise(id) != nil || !a.SelectPeer(id) || a.Recent(1)[0].State != "Pending" {
		t.Fatal("revocation")
	}
	b = mailNode(t, db, "Bob")
	if !b.SelectPeer(a.Self()) {
		t.Fatal("missing contact")
	}
	files := b.Transfers()
	p := transfer.Packet{ID: randomID(), Op: "offer", Name: "pending.txt", Size: 1, Digest: strings.Repeat("a", 64)}
	if _, err := files.MailOffer(t.Context(), p); err != nil || !files.Incoming() {
		t.Fatal("missing mailbox preview", err)
	}
	linkMail(t, a, b)
	eventuallyRoom(t, func() bool { return b.office.advertise(a.Self()) == nil && a.Recent(1)[0].State == "Delivered" })
	if files.Incoming() {
		t.Fatal("peer revocation left a stale mailbox preview")
	}
	if !strings.Contains(a.Mailbox(args), "requested") || a.Forget(id) != "Removed" {
		t.Fatal("forget")
	}
	if a.office.advertise(id) != nil {
		t.Fatal("forgotten subscription")
	}
	if e := a.vault.View(func(tx *history.Tx) error {
		var sub consent
		if ok, e := tx.Get("consent/"+id, &sub); ok || e != nil {
			t.Fatal("stored consent")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestHostedReceiptBinding(t *testing.T) {
	a, b := mailNode(t, t.TempDir(), "Alice"), mailNode(t, t.TempDir(), "Bob")
	linkMail(t, a, b)
	id := b.Self()
	b.Close()
	waitIdle(t, a)
	for _, s := range []string{"first", "second"} {
		if a.Send(s) != "" {
			t.Fatal("send")
		}
	}
	r := a.Recent(2)
	if a.hostedStatus(a.Self(), r[0].ID, "Read", 0) == nil {
		t.Fatal("foreign receipt")
	}
	if a.hostedStatus(id, r[1].ID, "Read", 0) != nil || a.hostedStatus(id, r[1].ID, "Delivered", 0) != nil {
		t.Fatal("out of order")
	}
	p, e := a.mailOut(id)
	if e != nil || p.Message == nil || p.Message.ID != r[0].ID || a.Recent(1)[0].State != "Read" {
		t.Fatal("gap or regression")
	}
	if a.hostedStatus(id, r[0].ID, "Delivered", 0) != nil {
		t.Fatal("receipt")
	}
	p, e = a.mailOut(id)
	if e != nil || p.Message != nil {
		t.Fatal("replay")
	}
}

func TestHostedExpiryKeepsLocal(t *testing.T) {
	da := t.TempDir()
	a, b := mailNode(t, da, "Alice"), mailNode(t, t.TempDir(), "Bob")
	linkMail(t, a, b)
	id := b.Self()
	b.Close()
	waitIdle(t, a)
	if a.Send("must survive expiration") != "" {
		t.Fatal("local write")
	}
	before := a.Recent(1)[0]
	if e := a.hostedStatus(id, before.ID, "Queued", time.Now().Unix()-1); e != nil {
		t.Fatal(e)
	}
	a.Close()
	a = mailNode(t, da, "Alice")
	if !a.SelectPeer(id) || a.Recent(1)[0].State != "Pending" || a.Recent(1)[0].Text != before.Text {
		t.Fatal("expired state")
	}
	out, e := a.mailOut(id)
	if e != nil || out.Message == nil || out.Message.ID != before.ID {
		t.Fatal("direct resend lost")
	}
}

// Substitute only the OS-specific association and multicast binding. Unlock,
// encrypted permission lookup, discovery packets, Noise and replay are real.
func TestRememberedP2P(t *testing.T) {
	discovery := network.IsolatedLoopback()
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "Alice"), mailNode(t, db, "Bob")
	linkMail(t, a, b)
	bid := b.Self()
	for _, n := range []*Client{a, b} {
		if e := n.vault.Update(func(tx *history.Tx) error { return tx.Put(remembered, "mock-ap") }); e != nil {
			t.Fatal(e)
		}
		n.Close()
	}
	open := func(dir, ap string) *Client {
		c, e := openPrivateNetwork(Config{Dir: dir, ContactsOnly: true, Pass: []byte("synthetic pass")}, func(n *Client, id string) error {
			if id != ap {
				return denied
			}
			return n.startDiscovery(discovery, "127.0.0.1", "")
		})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(c.Close)
		if len(c.office.subs) > 0 {
			t.Fatal("unexpected relay")
		}
		return c
	}
	a = open(da, "different")
	if a.radar != nil || !a.SelectPeer(bid) || a.Send("no relay") != "" || a.Recent(1)[0].State != "Pending" {
		t.Fatal("network mismatch")
	}
	a.Close()
	a = open(da, "mock-ap")
	if !a.SelectPeer(bid) || a.radar == nil {
		t.Fatal("auto restore")
	}
	b = open(db, "mock-ap")
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Delivered" && b.Chats()[0].Unread == 1 })
	a.radar.Guard("changed")
	eventuallyRoom(t, func() bool { return a.WiFiPaused() && !b.Chats()[0].Online })
	if a.Send("after network change") != "" || a.Recent(1)[0].State != "Pending" {
		t.Fatal("unexpected delivery")
	}
	if !strings.Contains(a.RememberWiFi(false), "off") {
		t.Fatal("revoke")
	}
	a.Close()
	a = open(da, "mock-ap")
	if a.radar != nil || b.Chats()[0].Unread != 1 {
		t.Fatal("revocation")
	}
}
