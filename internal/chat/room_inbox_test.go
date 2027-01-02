package chat

import (
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/identity"
)

func TestRoomUnreadIndex(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("room password")
	r, err := unlockRoom(dir, pass, true, 1)
	checkRoom(t, err)
	defer func() {
		if r != nil {
			r.Close()
		}
	}()
	checkRoom(t, r.Create("room"))
	sender, key, err := identity.Simulation()
	checkRoom(t, err)
	id := sender.Self.String()
	roster := r.meta.List
	roster.Members[id] = member{Since: 2, Color: 2}
	checkRoom(t, r.sign(roster))
	var seq uint64
	receive := func(text string) Post {
		t.Helper()
		seq++
		p := Post{Author: id, Seq: seq, Version: 2, Group: roster.Group, Color: 2, Text: time.Unix(int64(seq), 0).UTC().Format(stampLayout) + text}
		p.Signature, err = key.Sign(p.bytes())
		checkRoom(t, err)
		checkRoom(t, r.record(p))
		return p
	}
	expect := func(count, first int, preview string) {
		t.Helper()
		v, err := r.Summary()
		checkRoom(t, err)
		if v.Unread != count || v.FirstUnread != first || v.Preview != preview || !v.Pinned || !v.Muted {
			t.Fatalf("unexpected summary %+v", v)
		}
	}
	checkRoom(t, r.Preference("pin", true))
	checkRoom(t, r.Preference("mute", true))
	first := receive("first")
	checkRoom(t, r.record(first))
	checkRoom(t, r.Send("self"))
	expect(1, 1, "self")
	receive("second")
	third := receive("third")
	receive("last")
	expect(4, 1, "last")
	if !r.MarkRead(3) || !r.MarkRead(3) || r.MarkRead(2) {
		t.Fatal("out of order reads")
	}
	expect(3, 1, "last")
	checkRoom(t, r.Delete(5))
	expect(2, 1, "third")
	receive(changePrefix + "edit " + roomTarget(third) + " 2] revised")
	receive(changePrefix + "recall " + roomTarget(third) + " 1] " + recalled)
	expect(2, 1, "revised")
	checkRoom(t, r.Close())
	r, err = unlockRoom(dir, pass, false, 0)
	checkRoom(t, err)
	expect(2, 1, "revised")
	v, err := r.Summary()
	checkRoom(t, err)
	if v.Updated != 3000 || r.MarkRead(7) {
		t.Fatalf("incorrect timestamp or hidden action marked read: %+v", v)
	}
	receive(changePrefix + "recall " + roomTarget(first) + " 1] " + recalled)
	expect(1, 4, "revised")
	receive(changePrefix + "recall " + roomTarget(third) + " 3] " + recalled)
	expect(0, 0, recalled)
	if r.MarkRead(4) {
		t.Fatal("marked recalled message read")
	}
	receive("after recall")
	expect(1, 10, "after recall")
	checkRoom(t, r.Remove(id))
	if !r.MarkRead(10) {
		t.Fatal("post by departed member remained unread")
	}
	expect(0, 0, "after recall")
	checkRoom(t, r.Delete(0))
	expect(0, 0, "")
	checkRoom(t, r.Close())
	if v, e := r.Summary(); e == nil || v.Preview != "" || v.Name != "" {
		t.Fatal("closed room retained metadata")
	}
}
