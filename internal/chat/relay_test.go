package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
)

func connectRelay(t *testing.T, a, b *Client) {
	t.Helper()
	a.SelectPeer("")
	a.Trust(b.Self(), "Peer")
	b.Trust(a.Self(), "Peer")
	if s := a.Connect(b.Address()); s != "Connecting..." {
		t.Fatal(s)
	}
	attached := func(n *Client, id string) bool {
		n.office.mu.Lock()
		defer n.office.mu.Unlock()
		return n.office.links[id] != nil
	}
	eventuallyRoom(t, func() bool { return attached(a, b.Self()) && attached(b, a.Self()) })
}

func TestLocalRelay(t *testing.T) {
	da, db, dh := t.TempDir(), t.TempDir(), t.TempDir()
	a, b, h := mailNode(t, da, "Alice"), mailNode(t, db, "Bob"), mailNode(t, dh, "helper")
	aid, bid, hid := a.Self(), b.Self(), h.Self()
	connectRelay(t, a, h)
	connectRelay(t, b, h)
	connectRelay(t, a, b)
	if !a.SelectPeer(bid) || !b.SelectPeer(aid) {
		t.Fatal("selection")
	}
	if !strings.Contains(a.Relay([]string{"via", bid}), "different") {
		t.Fatal("self relay")
	}
	if !strings.Contains(a.Relay([]string{"via", hid}), "requested") || b.office.advertise(aid) != nil {
		t.Fatal("one-sided confirmation")
	}
	if !strings.Contains(b.Relay([]string{"via", hid}), "requested") {
		t.Fatal("second confirmation")
	}
	eventuallyRoom(t, func() bool {
		return strings.HasPrefix(a.RelayHint(), "Relay enabled") && strings.HasPrefix(b.RelayHint(), "Relay enabled")
	})
	checkRoom(t, b.Shutdown())
	eventuallyRoom(t, func() bool { return !a.connected(bid) })
	const secret = "secret body including a reply snippet"
	if msg := a.Send(secret); msg != "" {
		t.Fatal(msg)
	}
	eventuallyRoom(t, func() bool { return strings.Contains(a.RelayHint(), "failed") })
	if a.Recent(1)[0].State != "Pending" {
		t.Fatal("helper did not opt in")
	}
	if !strings.Contains(h.Relay([]string{"allow", aid, bid}), "carry") {
		t.Fatal("permission")
	}
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Queued" })
	checkRoom(t, a.Shutdown())
	checkRoom(t, h.Shutdown())
	raw, err := os.ReadFile(filepath.Join(dh, "private.db"))
	if err != nil || bytes.Contains(raw, []byte(secret)) {
		t.Fatal("unsafe helper storage", err)
	}

	// The only live copy in transit is the sealed one on the helper.
	h = mailNode(t, dh, "helper")
	b = mailNode(t, db, "Bob")
	// Simulate losing the last direct acknowledgement: Bob already
	// pinned Alice's key, but must not upload new messages yet.
	b.office.mu.Lock()
	partial := b.office.subs[aid].consent
	partial.Ready = false
	b.office.replace(aid, partial)
	b.office.mu.Unlock()
	connectRelay(t, b, h)
	if !b.SelectPeer(aid) || b.Current() != nil {
		t.Fatal("unexpected direct link")
	}
	eventuallyRoom(t, func() bool { return len(b.Recent(1)) == 1 })
	if row := b.Recent(1)[0]; row.Sent || row.Text != secret {
		t.Fatal("incorrect delivery")
	}
	if !strings.Contains(b.RelayHint(), "Waiting for direct confirmation") {
		t.Fatal("premature send grant")
	}
	b.office.mu.Lock()
	link := b.office.links[hid]
	b.office.mu.Unlock()
	eventuallyRoom(t, func() bool {
		items, e := link.Do(t.Context(), aid, "list", mailbox.Item{})
		return e == nil && len(items) == 0
	})
	checkRoom(t, b.Shutdown())
	a = mailNode(t, da, "Alice")
	connectRelay(t, a, h)
	if !a.SelectPeer(bid) || a.Current() != nil {
		t.Fatal("unexpected direct link")
	}
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Delivered" })
	if a.Forget(hid) != "Removed" || a.office.advertise(bid) != nil {
		t.Fatal("forgotten device retained relay consent")
	}
	if e := a.vault.View(func(tx *history.Tx) error {
		var c consent
		if ok, e := tx.Get(relayKey+bid, &c); ok || e != nil {
			return history.ErrLocked
		}
		return nil
	}); e != nil {
		t.Fatal("persisted consent", e)
	}
}

// A long direct-only backlog must not permanently hide newer messages.
func TestRelayWindow(t *testing.T) {
	a, b := mailNode(t, t.TempDir(), "a"), mailNode(t, t.TempDir(), "b")
	linkMail(t, a, b)
	id := b.Self()
	b.Close()
	waitIdle(t, a)
	for range 65 {
		if msg := a.Send("queued"); msg != "" {
			t.Fatal(msg)
		}
	}
	var c relayCursor
	rows, _, e := a.outgoing(id, 64, &c)
	if e != nil || len(rows) != 0 || c.text != 64 {
		t.Fatal("first window", e)
	}
	rows, _, e = a.outgoing(id, 64, &c)
	if e != nil || len(rows) != 1 || rows[0].Number != 65 {
		t.Fatal("next window", e)
	}
	checkRoom(t, a.Delete(1))
	rows, _, e = a.outgoing(id, 64, &c)
	if e != nil || len(rows) != 1 || rows[0].Number != 65 {
		t.Fatal("head deletion must not move later positions", e)
	}
	// A gap inside the queue still moves the next cursor.
	checkRoom(t, a.Delete(3))
	rows, _, e = a.outgoing(id, 64, &c)
	if e != nil || len(rows) != 0 || c.text != 0 {
		t.Fatal("compaction", e)
	}
	rows, _, e = a.outgoing(id, 64, &c)
	if e != nil || len(rows) != 1 || rows[0].Number != 65 {
		t.Fatal("after compaction", e)
	}
}
