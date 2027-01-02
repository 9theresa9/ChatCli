package chat

import (
	"math"
	"strings"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestTimeline(t *testing.T) {
	n := mailNode(t, t.TempDir(), "reader")
	known := func() string {
		key, _, err := crypto.GenerateEd25519Key(nil)
		checkRoom(t, err)
		id, err := peer.IDFromPrivateKey(key)
		checkRoom(t, err)
		n.mu.Lock()
		defer n.mu.Unlock()
		checkRoom(t, n.remember(id.String(), true))
		return id.String()
	}
	contact, device, other := known(), known(), known()
	if !n.SelectPeer(contact) {
		t.Fatal("select")
	}
	for _, page := range []int{-1, 0, 2, math.MaxInt} {
		if _, err := n.Timeline(contact, page); err == nil {
			t.Fatal("page accepted", page)
		}
	}
	if _, err := n.Timeline(other, 1); err == nil {
		t.Fatal("wrong focus")
	}
	checkRoom(t, n.saveDirect(contact, directMessage{ID: randomID(), Text: "local-middle", At: 2000}, false))
	one := mirrorPage{Index: 1, Ref: syncRef{Peer: contact, Number: 3, Digest: randomID()}, Text: "copy-first", At: 1000, Sent: true, Edited: true, State: "Read"}
	checkRoom(t, n.acceptCopy(device, &one))
	view := func(page int) string {
		s, err := n.Timeline(contact, page)
		checkRoom(t, err)
		return s
	}
	if strings.Contains(view(1), "copy-first") {
		t.Fatal("unilateral grant")
	}
	checkRoom(t, n.LinkDevice(device, true))
	checkRoom(t, n.acceptCopy(device, &one))
	two := mirrorPage{Index: 2, Ref: syncRef{Peer: other, Number: 1, Digest: randomID()}, Text: "wrong-contact", At: 2000}
	checkRoom(t, n.acceptCopy(device, &two))
	three := mirrorPage{Index: 3, Ref: syncRef{Peer: contact, Number: 4, Digest: randomID()}, Text: "copy-last", At: 3000}
	checkRoom(t, n.acceptCopy(device, &three))
	s := view(1)
	for _, word := range []string{"copy-first", "local-middle", "copy-last", "/mirror 1 ", "/mirror 3 ", "local #1", "edited Read", device[len(device)-8:]} {
		if !strings.Contains(s, word) {
			t.Fatalf("missing %q in %s", word, s)
		}
	}
	if strings.Index(s, "copy-first") >= strings.Index(s, "local-middle") || strings.Index(s, "copy-last") <= strings.Index(s, "local-middle") || strings.Contains(s, "wrong-contact") {
		t.Fatal(s)
	}
	if n.Recent(1)[0].State == "Read" {
		t.Fatal("timeline marked a message read")
	}
	three.Index, three.Recalled = 4, true
	checkRoom(t, n.acceptCopy(device, &three))
	if s = view(1); !strings.Contains(s, recalled) || strings.Contains(s, "copy-last") {
		t.Fatal(s)
	}
	_, err := n.Copies(1, true)
	checkRoom(t, err)
	one.Index = 5
	checkRoom(t, n.acceptCopy(device, &one))
	if s = view(1); strings.Contains(s, "copy-first") || !strings.Contains(s, "awaiting source 1") {
		t.Fatal(s)
	}
	one.Index, one.Deleted = 6, true
	forged := one
	forged.Ref.Digest = randomID()
	if n.acceptCopy(device, &forged) == nil {
		t.Fatal("unrelated deletion confirmation")
	}
	checkRoom(t, n.acceptCopy(device, &one))
	if s = view(1); !strings.Contains(s, "awaiting source 0") || !strings.Contains(s, "deleted at source 1") {
		t.Fatal(s)
	}
	checkRoom(t, n.LinkDevice(device, false))
	if strings.Contains(view(1), "/mirror ") {
		t.Fatal("revoked origin")
	}
	for i := range timelineWindow {
		checkRoom(t, n.saveDirect(contact, directMessage{ID: randomID(), Text: "new", At: int64(4000 + i)}, false))
	}
	if s = view(1); strings.Contains(s, "local-middle") || !strings.Contains(s, "/timeline 2") {
		t.Fatal(s)
	}
	if !strings.Contains(view(2), "local-middle") {
		t.Fatal("missing second page")
	}
	n.Close()
	if _, err := n.Timeline(contact, 1); err != ErrHistoryLocked {
		t.Fatal("locked", err)
	}
}
