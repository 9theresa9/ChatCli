package chat

import (
	"context"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/identity"
)

func observeMessages(t *testing.T) (*extension.Registry, <-chan extension.Message) {
	t.Helper()
	r := &extension.Registry{}
	events := make(chan extension.Message, 8)
	if err := r.OnMessage(func(ctx context.Context, m extension.Message) error {
		events <- m
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return r, events
}

func expectMessage(t *testing.T, events <-chan extension.Message, id string, room, outgoing bool) {
	t.Helper()
	select {
	case m := <-events:
		if m.ID != id || m.Room != room || m.Outgoing != outgoing || m.At.IsZero() {
			t.Fatal(m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing message event")
	}
}

func TestPrivateMessageHooks(t *testing.T) {
	registry, events := observeMessages(t)
	n, err := Open(Config{Dir: t.TempDir(), Pass: []byte("test passphrase"), Extensions: registry})
	checkRoom(t, err)
	defer n.Close()
	peer := testNode(t).Self()
	n.Trust(peer, "Peer")
	n.mu.Lock()
	err = n.remember(peer, true)
	n.mu.Unlock()
	checkRoom(t, err)
	if n.SendTo("unknown", "invalid") == "" || n.SendTo(peer, "private body") != "" {
		t.Fatal("send")
	}
	expectMessage(t, events, peer, false, true)
	msg := directMessage{ID: randomID(), Text: "quoted content", At: 1}
	checkRoom(t, n.saveDirect(peer, msg, false))
	expectMessage(t, events, peer, false, false)
	checkRoom(t, n.saveDirect(peer, msg, false))
	if n.SendTo(peer, "after duplicate") != "" {
		t.Fatal("send")
	}
	expectMessage(t, events, peer, false, true)
}

func TestRoomMessageHooks(t *testing.T) {
	registry, events := observeMessages(t)
	r, err := OpenRoom(t.TempDir(), []byte("test passphrase"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	r.SetExtensions(registry)
	checkRoom(t, r.Create("secret name"))
	other, key, err := identity.Simulation()
	checkRoom(t, err)
	l := r.meta.List
	id := other.Self.String()
	l.Members[id] = member{Since: l.Version + 1, Color: 1}
	checkRoom(t, r.sign(l))
	checkRoom(t, r.Send("private text"))
	expectMessage(t, events, l.Group, true, true)
	p := Post{Group: l.Group, Author: id, Color: 1, Seq: 1, Version: r.meta.List.Version, Text: "private quote"}
	if r.record(p) == nil {
		t.Fatal("unsigned post")
	}
	p.Signature, err = key.Sign(p.bytes())
	checkRoom(t, err)
	checkRoom(t, r.record(p))
	expectMessage(t, events, l.Group, true, false)
	checkRoom(t, r.record(p))
	checkRoom(t, r.Send("after replay"))
	expectMessage(t, events, l.Group, true, true)
}
