package chat

import (
	"encoding/json"
	"github.com/9theresa9/ChatCli/internal/network"
	"os"
	"strings"
	"testing"
	"time"
)

func mailNode(t *testing.T, dir string, name string) *Client {
	t.Helper()
	n, e := Open(Config{Dir: dir, Pass: []byte("synthetic pass"), Name: name})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(n.Close)
	return n
}
func linkMail(t *testing.T, a, b *Client) {
	t.Helper()
	a.Trust(b.Self(), "Peer")
	b.Trust(a.Self(), "Peer")
	if a.Connect(b.Address()) != "Connecting..." {
		t.Fatal("connect")
	}
	eventuallyRoom(t, func() bool { return a.Current() != nil && b.Current() != nil })
}
func TestMail(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "seele"), mailNode(t, db, "Luna")
	linkMail(t, a, b)
	b.Close()
	waitIdle(t, a)
	if !a.SetColor(7) {
		t.Fatal("color")
	}
	if v := a.Send("offline"); v != "" {
		t.Fatal(v)
	}
	first := a.Recent(10)
	if len(first) != 1 || first[0].State != "Pending" || first[0].At == 0 || first[0].Color != 7 {
		t.Fatal(first)
	}
	a.Close()
	a = mailNode(t, da, "new-name")
	b = mailNode(t, db, "Luna")
	if !a.SetColor(4) {
		t.Fatal("color")
	}
	if !a.SelectPeer(b.Self()) {
		t.Fatal("missing contact")
	}
	linkMail(t, a, b)
	eventuallyRoom(t, func() bool { return len(a.Recent(10)) == 1 && a.Recent(10)[0].State == "Delivered" })
	if b.Recent(10)[0].Color != 7 || b.Recent(10)[0].Name != "seele" || b.Recent(10)[0].At != first[0].At {
		t.Fatal("archive")
	}
	time.Sleep(time.Millisecond * 300)
	if a.Recent(10)[0].State != "Delivered" {
		t.Fatal("false read")
	}
	if !b.MarkRead(1) {
		t.Fatal("mark")
	}
	eventuallyRoom(t, func() bool { return a.Recent(10)[0].State == "Read" })
	if e := b.saveDirect(a.Self(), first[0].directMessage, false); e != nil || len(b.Recent(10)) != 1 {
		t.Fatal("duplicate")
	}
	b.Forget(a.Self())
	if b.SelectPeer(a.Self()) || !strings.Contains(b.Send("blocked"), "Offline") {
		t.Fatal("revoked")
	}
}

func TestOfflineFile(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "a"), mailNode(t, db, "b")
	linkMail(t, a, b)
	b.Close()
	waitIdle(t, a)
	path := t.TempDir() + "/中文 file.bin"
	for i := 1; i <= 2; i++ {
		if err := os.WriteFile(path, []byte("snapshot"), 0600); err != nil {
			t.Fatal(err)
		}
		h := a.Transfers()
		fn, e := h.Prepare(path)
		if e != nil {
			t.Fatal(e)
		}
		fn()
		h.Confirm()
		os.Remove(path)
		a.Close()
		a, b = mailNode(t, da, "a"), mailNode(t, db, "b")
		linkMail(t, a, b)
		eventuallyRoom(t, func() bool { return b.Transfers().Incoming() })
		b.Transfers().Answer(1, i == 1)
		eventuallyRoom(t, func() bool { return strings.Contains(a.Transfers().Status(), "File:") })
		b.Close()
		waitIdle(t, a)
	}
	b = mailNode(t, db, "b")
	linkMail(t, a, b)
	time.Sleep(time.Second)
	h := b.Transfers()
	if h.Incoming() || !strings.Contains(h.Catalog("/files", "", true), "#1 ") || strings.Contains(h.Catalog("/files", "", true), "#2 ") {
		t.Fatal(h.Status())
	}
}

func TestManualReconnectRoutesMessages(t *testing.T) {
	me := mailNode(t, t.TempDir(), "me")
	a := mailNode(t, t.TempDir(), "A")
	b := mailNode(t, t.TempDir(), "B")
	linkMail(t, me, a)
	me.Disconnect()
	waitIdle(t, me)
	waitIdle(t, a)
	if err := me.Send("offline for A"); err != "" {
		t.Fatal(err)
	}

	me.Trust(b.Self(), "B")
	b.Trust(me.Self(), "me")
	if got := me.Connect(b.Address()); got != "Connecting..." {
		t.Fatal(got)
	}
	// Wait for the authenticated link independently of the selected chat.
	eventuallyRoom(t, func() bool {
		for _, peer := range me.Chats() {
			if peer.ID == b.Self() && peer.Online {
				return true
			}
		}
		return false
	})
	if err := me.Send("only for B"); err != "" {
		t.Fatal(err)
	}
	if rows, err := me.directHistory(a.Self(), 0, 10); err != nil || len(rows) != 1 || rows[0].Text != "offline for A" || rows[0].State != "Pending" {
		t.Fatalf("A's offline queue after connecting to B: %+v, %v", rows, err)
	}
	if current := me.Current(); current == nil || current.ID != b.Self() || me.Focus() != b.Self() {
		t.Fatal("manual connection did not select B")
	}
	eventuallyRoom(t, func() bool {
		rows := b.Recent(10)
		return len(rows) == 1 && rows[0].Text == "only for B"
	})

	// A reconnects from the other end. Flush its queue without leaving B.
	if got := a.Connect(me.Address()); got != "Connecting..." {
		t.Fatal(got)
	}
	eventuallyRoom(t, func() bool {
		rows := a.Recent(10)
		return len(rows) == 1 && rows[0].Text == "offline for A"
	})
	if current := me.Current(); current == nil || current.ID != b.Self() || me.Focus() != b.Self() {
		t.Fatal("incoming connection stole the selected chat")
	}
}

func TestSelectionDuringManualConnect(t *testing.T) {
	me := mailNode(t, t.TempDir(), "me")
	a := mailNode(t, t.TempDir(), "A")
	b := mailNode(t, t.TempDir(), "B")
	linkMail(t, me, a)
	me.SelectPeer("")
	if got := me.Trust(b.Self(), "B"); got != "Trusted "+b.Self() {
		t.Fatal(got)
	}
	if got := b.Trust(me.Self(), "me"); got != "Trusted "+me.Self() {
		t.Fatal(got)
	}

	// Hold B's accept loop until the user selects A after issuing /connect B.
	addr := b.Address()
	b.mu.Lock()
	result := me.Connect(addr)
	selected := me.SelectPeer(a.Self())
	b.mu.Unlock()
	if result != "Connecting..." || !selected {
		t.Fatalf("connect B: %s, select A: %t", result, selected)
	}
	eventuallyRoom(t, func() bool {
		peers := me.Chats()
		return len(peers) == 2 && peers[0].Online && peers[1].Online
	})
	if current := me.Current(); current == nil || current.ID != a.Self() || me.Focus() != a.Self() {
		t.Fatal("late handshake with B replaced the newer selection of A")
	}
	if err := me.Send("still for A"); err != "" {
		t.Fatal(err)
	}
	eventuallyRoom(t, func() bool {
		rows := a.Recent(1)
		return len(rows) == 1 && rows[0].Text == "still for A"
	})
}

func TestBackgroundIsolation(t *testing.T) {
	a, b, c := mailNode(t, t.TempDir(), "same"), mailNode(t, t.TempDir(), "same"), mailNode(t, t.TempDir(), "same")
	linkMail(t, a, b)
	a.SelectPeer("")
	linkMail(t, a, c)
	if !a.SelectPeer(c.Self()) {
		t.Fatal("select")
	}
	if b.Send("not in c") != "" {
		t.Fatal("send")
	}
	eventuallyRoom(t, func() bool { return b.Recent(1)[0].State == "Delivered" })
	if len(a.Recent(10)) != 0 || len(a.Chats()) != 2 {
		t.Fatal("crossed")
	}
	if a.applyAck(c.Self(), mailPage{Read: b.Recent(1)[0].ID}) == nil {
		t.Fatal("foreign ack")
	}
	if !a.SelectPeer(b.Self()) || a.Recent(1)[0].Text != "not in c" {
		t.Fatal("missing")
	}
	if a.MarkRead(2) || b.Recent(1)[0].State != "Delivered" {
		t.Fatal("false read")
	}
}

// The real guided transport uses the same loopback discovery paths as the
// simulator but persistent identities. Neither side focuses a chat on restart.
func TestRediscoverWithoutFocus(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "alpha"), mailNode(t, db, "beta")
	linkMail(t, a, b)
	b.Close()
	waitIdle(t, a)
	if a.Send("queued") != "" {
		t.Fatal("offline")
	}
	a.Close()
	discovery := network.IsolatedLoopback()
	start := func(d string) *Client {
		n, e := Open(Config{Guided: true, Adapter: discovery, Dir: d, Pass: []byte("synthetic pass")})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(n.Close)
		return n
	}
	a, b = start(da), start(db)
	eventuallyRoom(t, func() bool { rows := b.Chats(); return len(rows) == 1 && rows[0].Unread == 1 && rows[0].Online })
	if b.Focus() != "" || a.Focus() != "" || b.MarkRead(1) {
		t.Fatal("focus changed")
	}
	a.SelectPeer(b.Self())
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Delivered" })
	b.SelectPeer(a.Self())
	if b.Recent(1)[0].Text != "queued" {
		t.Fatal("missing")
	}
}

func TestCancelOfflineAndRevoke(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "a"), mailNode(t, db, "b")
	linkMail(t, a, b)
	id := b.Self()
	b.Close()
	waitIdle(t, a)
	path := t.TempDir() + "/cancel.bin"
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	queue := func() {
		h := a.Transfers()
		prepare, e := h.Prepare(path)
		if e != nil {
			t.Fatal(e)
		}
		prepare()
		h.Confirm()
		if !strings.Contains(h.Status(), "Pending:") {
			t.Fatal(h.Status())
		}
	}
	queue()
	a.Transfers().Cancel()
	a.Close()
	a = mailNode(t, da, "a")
	if !a.SelectPeer(id) || a.Transfers().Status() != "" {
		t.Fatal("cancel lost")
	}
	queue()
	if a.Send("revoked pending") != "" || a.Forget(id) != "Removed" {
		t.Fatal("revoke")
	}
	a.Close()
	a = mailNode(t, da, "a")
	if a.SelectPeer(id) || len(a.Chats()) > 0 {
		t.Fatal("revived")
	}
	b = mailNode(t, db, "b")
	linkMail(t, a, b)
	time.Sleep(500 * time.Millisecond)
	if b.Transfers().Incoming() || len(b.Recent(10)) != 0 {
		t.Fatal("revoked queue sent")
	}
}

func TestMessageColors(t *testing.T) {
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "seele"), mailNode(t, db, "Luna")
	linkMail(t, a, b)
	for i, c := range []int{1, 10, 3} {
		if !a.SetColor(c) || a.Send("你好") != "" {
			t.Fatal("send")
		}
		eventuallyRoom(t, func() bool { return len(b.Recent(10)) == i+1 })
	}
	if !b.SetColor(6) || b.Send("reply") != "" {
		t.Fatal("reply")
	}
	eventuallyRoom(t, func() bool { return len(a.Recent(10)) == 4 })
	aid, bid := a.Self(), b.Self()
	a.Close()
	b.Close()
	for d, id := range map[string]string{da: bid, db: aid} {
		n := mailNode(t, d, "changed")
		if !n.SelectPeer(id) {
			t.Fatal("peer")
		}
		rows := n.Recent(10)
		for i, c := range []int{1, 10, 3, 6} {
			if len(rows) != 4 || int(rows[i].Color) != c {
				t.Fatal(rows)
			}
		}
	}
}

func TestMailPaletteCompatibility(t *testing.T) {
	var m directMessage
	if json.Unmarshal([]byte(`{"Text":"legacy"}`), &m) != nil || m.Color != 0 || strings.Contains(string(encoded(m)), "Color") {
		t.Fatal("legacy message")
	}
	for _, s := range []string{"0", "-1", "11", "null", "2.5", `"\\u001b[31m"`} {
		if json.Unmarshal([]byte(`{"Color":`+s+"}"), &m) == nil {
			t.Fatal("invalid color accepted", s)
		}
	}
	m = directMessage{ID: randomID(), At: 1, Text: "text", Color: 3}
	var old struct {
		ID, Name, Text string
		At             int64
	}
	if json.Unmarshal(encoded(m), &old) != nil || old.Text != m.Text || old.ID != m.ID {
		t.Fatal("old reader")
	}
	m.Text = "\x1b[31m"
	if validMail(m) {
		t.Fatal("ANSI accepted")
	}
}

// Switch two offline contact sessions to real loopback discovery. This tests
// reconnect and encrypted delivery without selecting a LAN interface.
func TestContactsOfflineRestart(t *testing.T) {
	discovery := network.IsolatedLoopback()
	da, db := t.TempDir(), t.TempDir()
	a, b := mailNode(t, da, "Alice"), mailNode(t, db, "Bob")
	linkMail(t, a, b)
	aid, bid := a.Self(), b.Self()
	a.Close()
	b.Close()
	open := func(dir string) *Client {
		c, err := Open(Config{ContactsOnly: true, Dir: dir, Pass: []byte("synthetic pass"), Color: 7})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		if c.radar != nil || c.LAN() || len(c.Chats()) != 1 || c.Chats()[0].Online || c.EnableWiFi(network.Adapter{}) == nil {
			t.Fatal("implicit discovery")
		}
		return c
	}
	a = open(da)
	if !a.SelectPeer(bid) || a.Send("offline after restart") != "" {
		t.Fatal("queue")
	}
	before := a.Recent(1)[0]
	if before.State != "Pending" {
		t.Fatal(before.State)
	}
	a.Close()
	a, b = open(da), open(db)
	if !a.SelectPeer(bid) || a.Recent(1)[0] != before || !a.SetColor(4) {
		t.Fatal("lost pending")
	}
	for _, c := range []*Client{a, b} {
		if err := c.startDiscovery(discovery, "127.0.0.1", ""); err != nil {
			t.Fatal(err)
		}
	}
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Delivered" })
	if b.Focus() != "" || b.Chats()[0].Unread != 1 {
		t.Fatal("background read")
	}
	a.Close()
	b.Close()
	a, b = open(da), open(db)
	for _, c := range []*Client{a, b} {
		if err := c.startDiscovery(discovery, "127.0.0.1", ""); err != nil {
			t.Fatal(err)
		}
	}
	eventuallyRoom(t, func() bool { return b.Chats()[0].Online })
	if !a.SelectPeer(bid) || a.Send("next") != "" || !b.SelectPeer(aid) {
		t.Fatal("reconnect")
	}
	eventuallyRoom(t, func() bool { return len(b.Recent(10)) >= 2 })
	rows := b.Recent(10)
	if len(rows) != 2 || rows[0].ID != before.ID || rows[0].Color != 7 || rows[0].At != before.At || rows[1].Text != "next" {
		t.Fatal("duplicate or changed message")
	}
}

func TestDirectOfferRefreshesContacts(t *testing.T) {
	a, b := mailNode(t, t.TempDir(), "alice"), mailNode(t, t.TempDir(), "bob")
	linkMail(t, a, b)
	b.SelectPeer("")
	path := t.TempDir() + "/file"
	if err := os.WriteFile(path, []byte("test data"), 0600); err != nil {
		t.Fatal(err)
	}
	h := a.Transfers()
	work, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	work()
	before := b.Revision()
	h.Confirm()
	eventuallyRoom(t, func() bool { return b.Revision() != before && b.Chats()[0].Invitation })
	before = b.Revision()
	h.Cancel()
	eventuallyRoom(t, func() bool { return b.Revision() != before && !b.Chats()[0].Invitation })
}
