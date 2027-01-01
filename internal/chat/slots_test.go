package chat

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/9theresa9/ChatCli/internal/network"
)

func TestRoomSlotIsolation(t *testing.T) {
	dir := t.TempDir()
	first, err := OpenRoom(dir, []byte("first password"), true, 1)
	checkRoom(t, err)
	defer first.Close()
	checkRoom(t, first.Create("original"))
	checkRoom(t, first.Send("first room only"))
	old := first.View(0)
	post, err := first.read(0)
	checkRoom(t, err)
	checkRoom(t, first.Start(network.IsolatedLoopback()))
	checkRoom(t, first.Close())

	second, err := OpenRoomSlot(dir, 2, []byte("second password"), true, 2)
	checkRoom(t, err)
	defer second.Close()
	checkRoom(t, second.Create("another"))
	if second.self == old.Self || second.meta.List.Group == post.Group || second.record(post) == nil || second.Count() != 0 {
		t.Fatal("cross-room identity or post")
	}
	checkRoom(t, second.Send("second room only"))
	checkRoom(t, second.Close())
	slots, err := RoomSlots(dir)
	if err != nil || !slices.Equal(slots, []int{1, 2}) {
		t.Fatal(slots, err)
	}
	if r, err := OpenRoomSlot(dir, 2, []byte("first password"), false, 0); err == nil {
		r.Close()
		t.Fatal("accepted another room's credentials")
	}
	for i, pass := range []string{"first password", "second password"} {
		r, err := OpenRoomSlot(dir, i+1, []byte(pass), false, 0)
		checkRoom(t, err)
		v := r.View(0)
		checkRoom(t, r.Close())
		if len(v.Posts) != 1 || v.Posts[0].Text != []string{"first room only", "second room only"}[i] || (v.Self == old.Self) != (i == 0) {
			t.Fatal("room history or identity changed")
		}
	}
}

func TestRoomSlotPaths(t *testing.T) {
	dir := t.TempDir()
	for _, slot := range []int{0, -1, MaxRoomSlot + 1} {
		if _, err := RoomExists(dir, slot); err == nil {
			t.Fatal("accepted slot", slot)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "rooms")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := RoomExists(dir, 2); err == nil {
		t.Fatal("followed a symlink into another archive")
	}
}
