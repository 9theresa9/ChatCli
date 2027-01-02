package chat

import (
	"maps"
	"net"
	"os"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
)

// Exercise encrypted indexed history with a signed roster, no discovery or
// live peers. Setup is excluded from the timed section of both benchmarks.
func storageRoom(t testing.TB, count int) (*Room, string) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := unlockRoom(t.TempDir(), []byte("synthetic benchmark"), true, 1)
	check(err)
	t.Cleanup(func() { check(r.Close()) })
	check(r.Create("Benchmark"))
	other, _, err := identity.Simulation()
	check(err)
	id := other.Self.String()
	list := r.meta.List
	list.Members = maps.Clone(list.Members)
	list.Members[id] = member{Since: 2, Color: 2}
	check(r.sign(list))
	text := time.Now().UTC().Format(stampLayout) + "signed benchmark"
	for first := 1; first <= count; {
		batch := make([]history.Entry, 0, min(1000, count-first+1))
		for len(batch) < cap(batch) {
			p := Post{Group: list.Group, Version: 2, Author: r.self, Seq: uint64(first), Color: 1, Text: text}
			p.Signature, err = r.key.Sign(p.bytes())
			check(err)
			batch = append(batch, history.Entry{Author: p.Author, Self: true, Seq: p.Seq, Data: encoded(p), OnAppend: func(tx *history.Tx) error {
				if err := r.track(tx, p); err != nil {
					return err
				}
				return appendAction(tx, "room", int(p.Seq), change{})
			}})
			first++
		}
		check(r.store.AppendBatch(batch))
	}
	r.seq = r.store.LocalSeq()
	c, peer := net.Pipe()
	t.Cleanup(func() { peer.Close() })
	r.peers[id] = c
	return r, id
}

func TestRoomStorageFixture(t *testing.T) {
	r, id := storageRoom(t, roomBatch+1)
	if err := r.Delete(1); err != nil {
		t.Fatal(err)
	}
	p, ok := r.page(r.peers[id], id, 2, 0, 0)
	if !ok || len(p.Posts) != roomBatch || p.Next != roomBatch+1 || p.Posts[0].Seq != 2 {
		t.Fatal("deleted message in sync page or unexpected cursor")
	}
}

func BenchmarkMillionRoomDelete(b *testing.B) {
	if os.Getenv("CHATCLI_MILLION") != "1" {
		b.Skip("opt-in")
	}
	const count = 1_000_000
	r, _ := storageRoom(b, count)
	b.ReportAllocs()
	i, position := 0, 0
	for b.Loop() {
		if i >= count {
			b.Fatal("specify -benchtime=100x to avoid exhausting fixture")
		}
		// Coprime stride visits distinct positions without a random source.
		if err := r.Delete(position + 1); err != nil {
			b.Fatal(err)
		}
		position = (position + 7919) % count
		i++
	}
}

func BenchmarkMillionRoomSyncPage(b *testing.B) {
	if os.Getenv("CHATCLI_MILLION") != "1" {
		b.Skip("opt-in")
	}
	const count = 1_000_000
	r, id := storageRoom(b, count)
	c := r.peers[id]
	b.ReportAllocs()
	cursor := 0
	for b.Loop() {
		p, ok := r.page(c, id, 2, cursor, 0)
		if !ok || len(p.Posts) != roomBatch || p.Next != cursor+roomBatch {
			b.Fatal("invalid page")
		}
		cursor = p.Next % count
	}
}
