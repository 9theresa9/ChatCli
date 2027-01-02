package chat

import (
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
)

func TestPrivateIndexedDelete(t *testing.T) {
	n := mailNode(t, t.TempDir(), "me")
	id := testNode(t).Self()
	n.Trust(id, "peer")
	n.mu.Lock()
	err := n.remember(id, true)
	n.mu.Unlock()
	checkRoom(t, err)
	if !n.SelectPeer(id) {
		t.Fatal("select")
	}
	first := directMessage{ID: randomID(), Text: "first", At: 1}
	checkRoom(t, n.saveDirect(id, first, false))
	add := func(text string) {
		t.Helper()
		checkRoom(t, n.saveDirect(id, directMessage{ID: randomID(), Text: text, At: 1}, false))
	}
	target := id + "/" + first.ID
	add(changePrefix + "edit " + target + " 1] revised")
	add("second")
	add(changePrefix + "react " + target + " 2] yes")
	add(changePrefix + "thread " + target + " 1] independent")
	add("unrelated")
	// Make an unrelated payload unreadable. Deleting the first message
	// should only need its children and the next unread catalog pointer.
	checkRoom(t, n.vault.Update(func(tx *history.Tx) error {
		var ref directRef
		if _, err := tx.Get(privateKey(id, 6), &ref); err != nil {
			return err
		}
		ref.Ref.Path = "data/missing.enc"
		return tx.Put(privateKey(id, 6), ref)
	}))
	checkRoom(t, n.Delete(1))
	checkRoom(t, n.Delete(1))
	checkRoom(t, n.vault.View(func(tx *history.Tx) error {
		var l directLog
		if _, err := tx.Get("log/"+id, &l); err != nil {
			return err
		}
		if l.Count != 6 || l.FirstUnread != 3 || l.Unread != 3 {
			t.Fatalf("unread changed %+v", l)
		}
		for i := 1; i <= 5; i++ {
			row, err := readDirect(tx, id, i)
			if err != nil {
				return err
			}
			if row.Deleted != (i == 1 || i == 2 || i == 4) {
				t.Fatalf("wrong tombstone #%d", i)
			}
		}
		var tail uint64
		if _, err := tx.Get("journal", &tail); err != nil {
			return err
		}
		if tail != 3 {
			t.Fatalf("want one sync record per deletion, got %d", tail)
		}
		return nil
	}))
}

func TestRoomActionIndexLegacy(t *testing.T) {
	r, err := unlockRoom(t.TempDir(), []byte("test password"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("room"))
	checkRoom(t, r.Send("target"))
	checkRoom(t, r.Change("edit", 1, "revision"))
	checkRoom(t, r.Change("react", 1, "ok"))
	checkRoom(t, r.Change("thread", 1, "independent"))
	p, err := r.read(0)
	checkRoom(t, err)
	// Remove only the new auxiliary entries to reproduce an old room.
	checkRoom(t, r.store.Update(func(tx *history.Tx) error {
		for _, key := range []string{"action-through/room", "action-head/room/" + roomTarget(p), "action-prev/room/3"} {
			if err := tx.Remove(key); err != nil {
				return err
			}
		}
		return nil
	}))
	checkRoom(t, r.Send("new"))
	checkRoom(t, r.Delete(1))
	for i := 0; i < 5; i++ {
		p, err := r.read(i)
		checkRoom(t, err)
		if p.Deleted != (i < 3) {
			t.Fatalf("wrong deletion #%d", i+1)
		}
	}
	checkRoom(t, r.Change("edit", 5, "edited"))
	// The legacy scan must not run a second time.
	checkRoom(t, r.store.Update(func(tx *history.Tx) error { return tx.ReplaceMessage(4, []byte("corrupt")) }))
	checkRoom(t, r.Delete(5))
	p, err = r.read(5)
	checkRoom(t, err)
	if !p.Deleted {
		t.Fatal("new action not indexed")
	}
}
