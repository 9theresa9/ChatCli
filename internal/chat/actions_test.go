package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/network"
)

func TestPrivateChangesAndLinkedDeletion(t *testing.T) {
	a, b := mailNode(t, t.TempDir(), "Alice"), mailNode(t, t.TempDir(), "Bob")
	linkMail(t, a, b)
	send := func(text string) {
		t.Helper()
		if e := a.Send(text); e != "" {
			t.Fatal(e)
		}
	}
	send("original")
	eventuallyRoom(t, func() bool { return len(b.Recent(5)) == 1 })
	orig := b.Recent(5)[0].directMessage
	if b.Change("edit", 1, "forged") == nil || b.Change("recall", 1, "") == nil || b.Change("react", 0, "x") == nil {
		t.Fatal("wrong author or index")
	}
	checkRoom(t, a.Change("edit", 1, "revision"))
	checkRoom(t, b.Change("react", 1, "ok"))
	checkRoom(t, b.Star(1, true))
	checkRoom(t, b.Change("thread", 1, "topic"))
	eventuallyRoom(t, func() bool {
		rows, _ := a.Entries(0)
		x := b.Recent(10)
		return len(rows) == 2 && len(x) == 2 && x[0].Edited && x[0].Starred && x[0].Reactions == "ok" && rows[0].Target == rows[1].Thread && rows[0].Text == "revision"
	})
	if c := b.Chats()[0]; c.Unread != 1 || c.FirstUnread != 1 {
		t.Fatal(c)
	}
	q, e := ParseSearch("original")
	checkRoom(t, e)
	checkRoom(t, b.Search(q))
	if len(q.Hits) != 0 {
		t.Fatal("stale search")
	}
	checkRoom(t, a.Change("recall", 1, ""))
	eventuallyRoom(t, func() bool { return b.Recent(10)[0].Recalled })
	if b.Chats()[0].Unread != 0 || b.MarkRead(1) {
		t.Fatal("recall generated read")
	}
	if a.Change("edit", 1, "revive") == nil {
		t.Fatal("edited recalled message")
	}
	checkRoom(t, b.Delete(1))
	checkRoom(t, b.saveDirect(a.Self(), orig, false))
	if rows := b.Recent(10); len(rows) != 1 || rows[0].Text != "topic" || b.Chats()[0].Unread != 0 {
		t.Fatal(rows)
	}

	checkRoom(t, a.LinkDevice(b.Self(), true))
	send("mirror me")
	eventuallyRoom(t, func() bool { return len(b.Recent(10)) == 2 })
	if text, e := b.Copies(0, false); e != nil || strings.Contains(text, "mirror me") {
		t.Fatal("unilateral sync", text, e)
	}
	checkRoom(t, b.LinkDevice(a.Self(), true))
	var num int
	eventuallyRoom(t, func() bool {
		text, e := b.Copies(0, false)
		if e != nil || !strings.Contains(text, "mirror me") {
			return false
		}
		for i := 1; i <= 10; i++ {
			s, e := b.Copies(i, false)
			if e == nil && strings.Contains(s, "mirror me") {
				num = i
				return true
			}
		}
		return false
	})
	before := a.Revision()
	_, e = b.Copies(num, true)
	checkRoom(t, e)
	eventuallyRoom(t, func() bool { return a.Revision() > before && len(a.Recent(50)) == 2 })
	if len(b.Recent(50)) != 2 {
		t.Fatal("mirror removed an independent contact record")
	}
	checkRoom(t, a.Delete(0))
	eventuallyRoom(t, func() bool { s, e := b.Copies(0, false); return e == nil && s == "No linked copies." })
}

func TestDeletePendingAndExpireRead(t *testing.T) {
	a, b := mailNode(t, t.TempDir(), "A"), mailNode(t, t.TempDir(), "B")
	linkMail(t, a, b)
	if s := b.Send("expire"); s != "" {
		t.Fatal(s)
	}
	eventuallyRoom(t, func() bool { return len(a.Recent(5)) == 1 })
	b.Close()
	waitIdle(t, a)
	checkRoom(t, a.Burn(60))
	if !a.MarkRead(1) {
		t.Fatal("mark")
	}
	for _, line := range []string{"discard", "keep"} {
		if e := a.Send(line); e != "" {
			t.Fatal(e)
		}
	}
	checkRoom(t, a.Delete(2))
	checkRoom(t, expire(a.vault, time.Now().Add(2*time.Minute), a.expireRead))
	out, e := a.mailOut(b.Self())
	checkRoom(t, e)
	if out.Message == nil || out.Message.Text != "keep" || out.Read != "" {
		t.Fatal("pruning", out)
	}
	if rows := a.Recent(20); len(rows) != 1 || rows[0].Number != 3 {
		t.Fatal(rows)
	}
	checkRoom(t, a.Delete(0))
	out, e = a.mailOut(b.Self())
	checkRoom(t, e)
	if out.Message != nil || len(a.Recent(20)) != 0 {
		t.Fatal("resurrected")
	}
}

func TestRoomChangesReadersAndDeviceRemoval(t *testing.T) {
	d := network.IsolatedLoopback()
	a, b := node(t, d), node(t, d)
	checkRoom(t, a.Create("Room"))
	invite(t, a, b)
	checkRoom(t, a.Send(RoomText("Alice", "original")))
	eventuallyRoom(t, func() bool { return len(b.View(0).Posts) == 1 })
	if b.Change("edit", 1, "forged") == nil {
		t.Fatal("author")
	}
	checkRoom(t, a.Change("edit", 1, "edited"))
	eventuallyRoom(t, func() bool { p := b.View(0).Posts; return len(p) == 1 && p[0].Text == "Alice: edited" })
	if s, e := a.Readers(1); e != nil || !strings.Contains(s, "Unread (1)") {
		t.Fatal(s, e)
	}
	if !b.MarkRead(1) {
		t.Fatal("not read")
	}
	eventuallyRoom(t, func() bool { s, e := a.Readers(1); return e == nil && strings.Contains(s, "Read (1)") })
	checkRoom(t, a.Change("recall", 1, ""))
	eventuallyRoom(t, func() bool { p := b.View(0).Posts; return len(p) == 1 && p[0].Recalled })
	checkRoom(t, a.LinkDevice(b.self, true))
	checkRoom(t, b.LinkDevice(a.self, true))
	checkRoom(t, b.Delete(1))
	eventuallyRoom(t, func() bool { return len(a.View(0).Posts) == 0 })
	checkRoom(t, a.Send("later"))
	eventuallyRoom(t, func() bool { p := b.View(0).Posts; return len(p) == 1 && p[0].Text == "later" && p[0].Number == 4 })
}

func TestRoomActionBoundaries(t *testing.T) {
	r, err := unlockRoom(t.TempDir(), []byte("test passphrase"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("Boundaries"))
	checkRoom(t, r.Send("before"))
	literal := `[sender "Peer"] literal`
	checkRoom(t, r.Change("edit", 1, literal))
	if r.Star(2, true) == nil {
		t.Fatal("starred control")
	}
	if _, err := r.Readers(2); err == nil {
		t.Fatal("readers for control")
	}
	checkRoom(t, r.Reply(1, "reply"))
	rows := r.View(0).Posts
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	if q, _ := SplitQuote(rows[1].Text); q.Snippet != literal {
		t.Fatal("lost literal", q)
	}
	checkRoom(t, r.Change("recall", 1, ""))
	if r.Star(1, true) == nil {
		t.Fatal("starred recall")
	}
	r.damaged = true
	if r.Preference("pin", true) == nil || r.Burn(5) == nil || r.Star(3, true) == nil {
		t.Fatal("wrote damaged room")
	}
}
