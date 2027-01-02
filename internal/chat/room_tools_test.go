package chat

import (
	"maps"
	"net"
	"strings"
	"testing"
)

func toolRooms(t *testing.T) (*Room, *Room) {
	t.Helper()
	open := func() *Room {
		r, err := unlockRoom(t.TempDir(), []byte("test password"), true, 1)
		checkRoom(t, err)
		t.Cleanup(func() { r.Close() })
		return r
	}
	a, b := open(), open()
	checkRoom(t, a.Create("room"))
	checkRoom(t, a.Send("pre-admission post"))
	list := a.meta.List
	list.Members = maps.Clone(list.Members)
	list.Members[b.self] = member{2, 2}
	checkRoom(t, a.sign(list))
	checkRoom(t, b.save(a.meta.List))
	return a, b
}

func TestRoomToolsDelegation(t *testing.T) {
	a, b := toolRooms(t)
	if a.PublishBoard("pin", "", 1) == nil {
		t.Fatal("pre-admission pin allowed")
	}
	if b.PublishBoard("notice", "forged", 0) == nil || b.SetAdmin(a.self, true) == nil {
		t.Fatal("unprivileged moderation")
	}
	checkRoom(t, a.SetAdmin(b.self, true))
	x, y := net.Pipe()
	defer x.Close()
	defer y.Close()
	a.peers[b.self], b.peers[a.self] = x, y
	version := a.meta.List.Version
	page, ok := a.page(x, b.self, version, 0, 0)
	if !ok || len(page.Posts) != 0 || page.Grant == nil {
		t.Fatal("bad grant or pre-admission history")
	}
	forged := *page.Grant
	forged.Revision++
	if b.acceptGrant(&forged) == nil {
		t.Fatal("accepted altered grant")
	}
	if !b.ingest(y, a.self, version, page) {
		t.Fatal("rejected signed grant")
	}
	if b.Remove(a.self) == nil || b.SetAdmin(a.self, true) == nil {
		t.Fatal("delegated membership management")
	}
	checkRoom(t, b.PublishBoard("notice", "lunch", 0))
	p, err := b.read(0)
	checkRoom(t, err)
	checkRoom(t, a.record(p))
	if result, err := a.Board("notice"); err != nil || !strings.Contains(result, "lunch") {
		t.Fatal(result, err)
	}
	checkRoom(t, b.PublishBoard("all", "meeting", 0))
	if rows := b.View(0).Posts; len(rows) != 2 || rows[1].Text != "@all meeting" {
		t.Fatal(rows)
	}
	checkRoom(t, a.SetAdmin(b.self, false))
	checkRoom(t, b.acceptGrant(a.meta.Grant))
	checkRoom(t, b.acceptGrant(page.Grant))
	if b.PublishBoard("all", "forged", 0) == nil {
		t.Fatal("revoked grant replay")
	}
	if result, err := a.Board("notice"); err != nil || strings.Contains(result, "lunch") {
		t.Fatal("retained revoked announcement", result, err)
	}
	checkRoom(t, a.SetAdmin(b.self, true))
	if result, err := a.Board("notice"); err != nil || strings.Contains(result, "lunch") {
		t.Fatal("old proof reused", result, err)
	}
	checkRoom(t, a.SetMemberAlias(b.self, "local alias"))
	if !strings.Contains(a.View(0).Members[0].Alias+a.View(0).Members[1].Alias, "local alias") {
		t.Fatal("missing alias")
	}
	old := a.meta.Grant
	checkRoom(t, a.Remove(b.self))
	if a.meta.Grant != nil || old.valid(a.meta.List) || a.meta.Aliases[b.self] != "" {
		t.Fatal("stale authorization or alias")
	}
	history := a.MembershipEvents()
	if len(history) != 3 || history[2].Joined || history[2].ID != b.self {
		t.Fatal(history)
	}
}

func TestRoomToolsPollAndPin(t *testing.T) {
	a, b := toolRooms(t)
	if a.Poll("bad | same | same") == nil || a.Poll("no alternatives") == nil {
		t.Fatal("invalid poll")
	}
	checkRoom(t, a.Poll("meeting | yes | no"))
	poll, err := a.read(1)
	checkRoom(t, err)
	checkRoom(t, b.record(poll))
	if b.Vote(1, 3) == nil || b.Vote(42, 1) == nil || a.Change("edit", 2, "swap options") == nil {
		t.Fatal("invalid vote or poll edit")
	}
	checkRoom(t, b.Vote(1, 1))
	checkRoom(t, b.Vote(1, 2))
	checkRoom(t, a.Vote(2, 2))
	for _, i := range []int{2, 1, 2} {
		v, err := b.read(i)
		checkRoom(t, err)
		checkRoom(t, a.record(v))
	}
	if result, err := a.Results(2); err != nil || !strings.Contains(result, "yes · 0") || !strings.Contains(result, "no · 2") {
		t.Fatal(result, err)
	}
	checkRoom(t, a.PublishBoard("pin", "", 2))
	if result, err := a.Board("pin"); err != nil || !strings.Contains(result, "meeting") {
		t.Fatal(result, err)
	}
	checkRoom(t, a.Delete(2))
	if result, err := a.Board("pin"); err != nil || strings.Contains(result, "meeting") {
		t.Fatal(result, err)
	}
	if _, err := a.Results(2); err == nil {
		t.Fatal("revealed deleted poll")
	}
	checkRoom(t, a.PublishBoard("pin", "", 0))
	if result, err := a.Board("pin"); err != nil || result != "No active item." {
		t.Fatal(result, err)
	}
}

func TestRoomToolsPersistence(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test password")
	a, err := unlockRoom(dir, pass, true, 1)
	checkRoom(t, err)
	checkRoom(t, a.Create("room"))
	checkRoom(t, a.Send(RoomText("", roomTool{"notice", "owner", "spoof"}.text())))
	if s, e := a.Board("notice"); e != nil || strings.Contains(s, "spoof") {
		t.Fatal(s, e)
	}
	checkRoom(t, a.PublishBoard("notice", "real", 0))
	checkRoom(t, a.Close())
	a, err = unlockRoom(dir, pass, false, 0)
	checkRoom(t, err)
	defer a.Close()
	if s, e := a.Board("notice"); e != nil || !strings.Contains(s, "real") {
		t.Fatal(s, e)
	}
	checkRoom(t, a.Change("recall", 2, ""))
	if s, e := a.Board("notice"); e != nil || strings.Contains(s, "real") {
		t.Fatal(s, e)
	}
}
