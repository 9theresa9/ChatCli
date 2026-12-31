package chat

import (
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
	if v := a.Send("offline"); v != "" {
		t.Fatal(v)
	}
	first := a.Recent(10)
	if len(first) != 1 || first[0].State != "Pending" || first[0].At == 0 {
		t.Fatal(first)
	}
	a.Close()
	a = mailNode(t, da, "new-name")
	b = mailNode(t, db, "Luna")
	if !a.SelectPeer(b.Self()) {
		t.Fatal("missing contact")
	}
	linkMail(t, a, b)
	eventuallyRoom(t, func() bool { return len(a.Recent(10)) == 1 && a.Recent(10)[0].State == "Delivered" })
	if b.Recent(10)[0].Name != "seele" || b.Recent(10)[0].At != first[0].At {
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
	start := func(d string) *Client {
		n, e := Open(Config{Guided: true, Dir: d, Pass: []byte("synthetic pass")})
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
		if !strings.Contains(h.Status(), "Queued:") {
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
