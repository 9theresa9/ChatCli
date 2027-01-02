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
	// A restarted device keeps its ID. Local shutdown does not guarantee
	// that its peer has removed the previous session yet. Wait for that
	// teardown before dialing once, as activate rejects duplicate IDs.
	id := a.Self()
	eventuallyRoom(t, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.sessions[id] == nil
	})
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

func TestRedundantRelay(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "A"), mailNode(t, db, "B")
	h, k := mailNode(t, t.TempDir(), "first"), mailNode(t, t.TempDir(), "second")
	aid, bid, hid, kid := a.Self(), b.Self(), h.Self(), k.Self()
	for _, helper := range []*Client{h, k} {
		connectRelay(t, a, helper)
		connectRelay(t, b, helper)
	}
	connectRelay(t, a, b)
	if !a.SelectPeer(bid) || !b.SelectPeer(aid) {
		t.Fatal("select")
	}
	for _, ids := range [][]string{{hid, hid}, {hid, bid}, {hid, "unknown"}, {hid, kid, hid}} {
		if strings.Contains(a.Relay(append([]string{"via"}, ids...)), "requested") {
			t.Fatal("invalid helper set")
		}
	}
	if !strings.Contains(a.Relay([]string{"via", hid, kid}), "requested") || !strings.Contains(b.Relay([]string{"via", hid}), "requested") {
		t.Fatal("request")
	}
	if err := a.negotiate(bid, b.office.advertise(aid)); err != nil || !strings.Contains(a.RelayHint(), "Waiting") {
		t.Fatal("accepted an unintended subset", err)
	}
	b.Relay([]string{"off"})
	if !strings.Contains(b.Relay([]string{"via", kid, hid}), "requested") {
		t.Fatal("second request")
	}
	eventuallyRoom(t, func() bool {
		return strings.HasPrefix(a.RelayHint(), "Relay enabled") && strings.HasPrefix(b.RelayHint(), "Relay enabled")
	})
	allow := []string{"allow", aid, bid}
	usage := []string{"usage", aid, bid}
	if !strings.Contains(h.Relay(allow), "carry") {
		t.Fatal("primary permission")
	}
	checkRoom(t, b.Shutdown())
	eventuallyRoom(t, func() bool { return !a.connected(bid) })
	if msg := a.Send("offline"); msg != "" {
		t.Fatal(msg)
	}
	file := filepath.Join(t.TempDir(), "attachment.bin")
	checkRoom(t, os.WriteFile(file, []byte("immutable snapshot"), 0600))
	load, err := a.Transfers().Prepare(file)
	checkRoom(t, err)
	load()
	a.Transfers().Confirm()
	checkRoom(t, os.Remove(file))
	eventuallyRoom(t, func() bool {
		return strings.Contains(a.Relay(nil), "2 awaiting replication") && strings.Contains(h.Relay(usage), "A → B: 2/128")
	})
	if strings.Contains(k.Relay(usage), "/128") {
		t.Fatal("unauthorized helper")
	}
	checkRoom(t, a.Shutdown())

	// The second helper becomes available on its own after a restart. No
	// plaintext file or direct connection to the recipient remains.
	if !strings.Contains(k.Relay(allow), "carry") {
		t.Fatal("second permission")
	}
	a = mailNode(t, da, "A")
	connectRelay(t, a, k)
	if !a.SelectPeer(bid) {
		t.Fatal("select")
	}
	eventuallyRoom(t, func() bool {
		return strings.Contains(a.Relay(nil), "0 awaiting replication") && strings.Contains(k.Relay(usage), "A → B: 2/128")
	})
	checkRoom(t, a.Shutdown())
	b = mailNode(t, db, "B")
	connectRelay(t, b, k)
	if !b.SelectPeer(aid) {
		t.Fatal("select")
	}
	eventuallyRoom(t, func() bool { return len(b.Recent(10)) == 1 && b.Transfers().Incoming() })
	b.Transfers().Answer(1, true)
	eventuallyRoom(t, func() bool {
		return strings.Contains(k.Relay(usage), "B → A: 2/128") && strings.Contains(k.Relay(usage), "A → B: 0/128")
	})
	if b.Recent(1)[0].Text != "offline" || !strings.Contains(b.Transfers().Catalog("/files", "", true), "#1 ") {
		t.Fatal("missing content")
	}
	checkRoom(t, b.Shutdown())

	// Signed receipts on K must retire H's redundant copies even though B
	// never met H again. The cleanup obligation survives a restart.
	a = mailNode(t, da, "A")
	connectRelay(t, a, k)
	if !a.SelectPeer(bid) {
		t.Fatal("select")
	}
	eventuallyRoom(t, func() bool {
		return a.Recent(1)[0].State == "Delivered" && strings.Contains(a.Relay(nil), "2 awaiting cleanup") && strings.Contains(k.Relay(usage), "B → A: 0/128")
	})
	checkRoom(t, a.Shutdown())
	a = mailNode(t, da, "A")
	connectRelay(t, a, h)
	if !a.SelectPeer(bid) {
		t.Fatal("select")
	}
	eventuallyRoom(t, func() bool {
		return strings.Contains(h.Relay(usage), "A → B: 0/128") && strings.Contains(a.Relay(nil), "0 awaiting cleanup")
	})
	if a.Forget(max(hid, kid)) != "Removed" || a.office.advertise(bid) != nil {
		t.Fatal("forgetting secondary retained grant")
	}
}
