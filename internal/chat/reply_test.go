package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/network"
)

func TestPrivateReply(t *testing.T) {
	dir := t.TempDir()
	a, b := mailNode(t, dir, "Alice"), mailNode(t, t.TempDir(), "Bob")
	linkMail(t, a, b)
	if err := b.Send("hello 世界"); err != "" {
		t.Fatal(err)
	}
	eventuallyRoom(t, func() bool { return len(a.Recent(1)) == 1 })
	bid := b.Self()
	if _, err := a.Reply(2, "invalid"); err != ErrReplyNumber {
		t.Fatal(err)
	}
	if _, err := a.Reply(1, strings.Repeat("x", network.MaxText)); err == nil {
		t.Fatal("oversize reply")
	}
	text, err := a.Reply(1, "yes")
	if err != nil {
		t.Fatal(err)
	}
	eventuallyRoom(t, func() bool { return len(b.Recent(3)) == 2 })
	received := b.Recent(1)[0]
	if received.Text != text {
		t.Fatal("wire changed reply")
	}
	var legacy struct{ Text string }
	if json.Unmarshal(encoded(received.directMessage), &legacy) != nil || legacy.Text != text {
		t.Fatal("old reader")
	}
	a.Close()
	a = mailNode(t, dir, "Alice")
	if !a.SelectPeer(bid) {
		t.Fatal("lost peer")
	}
	q, body := SplitQuote(a.Recent(1)[0].Text)
	if q.Number != 1 || q.Sender != Nickname(bid) || q.Snippet != "hello 世界" || body != "yes" {
		t.Fatal(q, body)
	}
	if _, err := a.Reply(2, "offline"); err != nil {
		t.Fatal(err)
	}
	q, body = SplitQuote(a.Recent(1)[0].Text)
	if q.Snippet != "yes" || body != "offline" {
		t.Fatal("nested quote", q, body)
	}
}

func TestRoomReplyLegacySignature(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test password")
	r, err := OpenRoom(dir, pass, true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("sample"))
	original := "a \"quoted\" ] message"
	checkRoom(t, r.Send(original))
	if r.Reply(0, "bad") != ErrReplyNumber || r.Reply(2, "bad") != ErrReplyNumber {
		t.Fatal("invalid reference")
	}
	checkRoom(t, r.Reply(1, "answer"))
	p, err := r.read(1)
	checkRoom(t, err)
	// Reconstruct exactly the original signing layout, without using Post.bytes.
	var old struct {
		Group, Author, Text string
		Version, Seq        uint64
		Color               int
		Signature           []byte
	}
	checkRoom(t, json.Unmarshal(encoded(p), &old))
	sig := old.Signature
	old.Signature = nil
	if !verifyRoom(old.Author, append([]byte("ChatCli/post/1\x00"), encoded(old)...), sig) {
		t.Fatal("legacy signature")
	}
	checkRoom(t, r.Close())
	r, err = OpenRoom(dir, pass, false, 0)
	checkRoom(t, err)
	defer r.Close()
	v := r.View(0)
	q, body := SplitQuote(v.Posts[1].Text)
	if v.Posts[0].Text != original || q.Sender != Nickname(v.Self) || q.Snippet != original || q.Number != 1 || body != "answer" {
		t.Fatal(q, body)
	}
	other := testNode(t)
	l := r.meta.List
	l.Members[other.Self()] = member{Since: l.Version + 1, Color: 1}
	checkRoom(t, r.sign(l))
	if r.Reply(1, "leak") == nil || r.Count() != 2 {
		t.Fatal("allowed a pre-admission quote")
	}
}

func TestQuoteBoundaries(t *testing.T) {
	for _, text := range []string{"legacy", "[reply #0 peer \"x\"] bad", "[reply #1 peer \"\\n\"] forged", "[reply #-1 missing"} {
		if q, body := SplitQuote(text); q.Number != 0 || body != text {
			t.Fatal(text)
		}
	}
	q := quote(12, testNode(t).Self(), strings.Repeat("猫", 90))
	if q.Snippet != strings.Repeat("猫", 48)+"…" {
		t.Fatal("unicode quote split")
	}
}

func TestRoomReplyLiteralHeader(t *testing.T) {
	r, err := OpenRoom(t.TempDir(), []byte("test password"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("sample"))
	const literal = `[reply #7 Bob "x"] hello`
	checkRoom(t, r.Send(RoomText("", literal)))
	checkRoom(t, r.Reply(1, RoomText("Alice", "answer")))
	checkRoom(t, r.Reply(2, RoomText("", literal)))
	checkRoom(t, r.Reply(3, "last"))
	posts := r.View(0).Posts
	for i, want := range []string{literal, "Alice: answer", literal} {
		q, _ := SplitQuote(posts[i+1].Text)
		if q.Number != i+1 || q.Snippet != want {
			t.Errorf("reply to #%d: got %+v, want snippet %q", i+1, q, want)
		}
	}
}
