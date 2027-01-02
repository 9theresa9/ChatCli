package transfer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
)

func addQueued(t *testing.T, h *Hub, name string, data []byte) {
	t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if err := h.Confirm(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func reloadQueue(t *testing.T, h *Hub) *Hub {
	t.Helper()
	dir, peer := h.dir, h.scope
	if err := h.vault.Close(); err != nil {
		t.Fatal(err)
	}
	vault, _, err := history.Unlock(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { vault.Close() })
	newHub := Archived(dir, vault, false)
	if err := newHub.Focus(peer); err != nil {
		t.Fatal(err)
	}
	return newHub
}

func TestQueueReopenPromoteCancelAndDelete(t *testing.T) {
	h := privateHub(t)
	for i := range queueLimit {
		addQueued(t, h, fmt.Sprintf("file-%d", i), []byte{byte(i)})
	}
	if _, err := h.Prepare("ignored"); err == nil {
		t.Fatal("queue grew beyond cap")
	}
	if !strings.Contains(h.Delete("all confirm"), "transfer") {
		t.Fatal("deleted an active file")
	}
	if err := h.CancelQueued(2); err != nil {
		t.Fatal(err)
	}
	h = reloadQueue(t, h)
	l := h.Attach("peer")
	defer l.Close()
	if !strings.Contains(h.Queue(), "#3 file-2") || strings.Contains(h.Queue(), "#2 file-1") {
		t.Fatal(h.Queue())
	}
	a := l.Next()
	if a == nil || a.Name != "file-0" {
		t.Fatal("lost head", a)
	}
	l.Receive(&Packet{Op: "cancel", ID: a.ID})
	b := l.Next()
	if b == nil || b.Name != "file-2" {
		t.Fatal("skipped wrong queued entry", b)
	}
	l.Receive(&Packet{Op: "accept", ID: b.ID})
	if p := l.Next(); p == nil || !bytes.Equal(p.Data, []byte{2}) {
		t.Fatal("snapshot lost")
	}
	l.Receive(&Packet{Op: "done", ID: b.ID})
	if err := h.CancelQueued(3); err == nil {
		t.Fatal("stale number cancelled next file")
	}
	for i := 4; i <= queueLimit; i++ {
		if err := h.CancelQueued(i); err != nil {
			t.Fatal(err)
		}
	}
	if l.Next() != nil || h.active != nil {
		t.Fatal("empty queue still active")
	}
	if !strings.Contains(h.Delete("3 confirm"), "removed") || !strings.Contains(h.Catalog("/files", "3", true), "#3 [deleted]") {
		t.Fatal("catalog tombstone missing")
	}
	if !strings.Contains(h.Catalog("/export", "3", true), "deleted file") {
		t.Fatal("deleted file exported")
	}
	if !strings.Contains(h.Delete("all confirm"), "removed") {
		t.Fatal("all")
	}
	addQueued(t, h, "after", []byte("new"))
	if h.active.number != queueLimit+1 {
		t.Fatal("reused file number")
	}
}

func TestParkedQueueAdvancesAfterReceipt(t *testing.T) {
	h := privateHub(t)
	addQueued(t, h, "one", []byte("one"))
	addQueued(t, h, "two", []byte("two"))
	first := h.active.offer
	in := first
	in.ID = strings.Repeat("b", 32)
	if _, err := h.MailOffer(t.Context(), in); err != nil || !h.Incoming() {
		t.Fatal("no incoming", err)
	}
	addQueued(t, h, "three", []byte("three"))
	if err := h.MailResult(first.ID, "Delivered", 0); err != nil || !h.Incoming() {
		t.Fatal("lost incoming", err)
	}
	h.Answer(1, false)
	h = reloadQueue(t, h)
	if h.active == nil || h.active.offer.Name != "two" || len(h.waiting) != 1 || h.waiting[0].Offer.Name != "three" {
		t.Fatal(h.Queue())
	}
}

func TestResumeAfterRestartWithExplicitConsent(t *testing.T) {
	a, b := privateHub(t), privateHub(t)
	data := bytes.Repeat([]byte("encrypted checkpoint content."), 18000)
	addQueued(t, a, "source.bin", data)
	x, y := a.Attach("peer"), b.Attach("peer")
	first := x.Next()
	y.Receive(first)
	b.Answer(1, true)
	x.Receive(y.Next())
	for range 17 {
		y.Receive(x.Next())
	}
	x.Close()
	y.Close()
	a, b = reloadQueue(t, a), reloadQueue(t, b)
	x, y = a.Attach("peer"), b.Attach("peer")
	defer x.Close()
	defer y.Close()
	y.Receive(x.Next())
	if !b.Incoming() || y.Next() != nil {
		t.Fatal("reused acceptance")
	}
	b.Answer(1, true)
	ack := y.Next()
	if ack == nil || ack.Offset != 17*Chunk || len(ack.Digest) != 64 {
		t.Fatal(ack)
	}
	x.Receive(ack)
	for offset := ack.Offset; offset < len(data); offset += Chunk {
		p := x.Next()
		if p == nil || p.Offset != offset {
			t.Fatalf("expected resumed offset %d", offset)
		}
		y.Receive(p)
	}
	if p := y.Next(); p == nil || p.Op != "done" {
		t.Fatal("completion missing", p)
	} else {
		x.Receive(p)
	}
	if err := b.vault.View(func(tx *history.Tx) error {
		_, got, err := tx.File("peer", 1)
		if err != nil || !bytes.Equal(got, data) {
			return history.ErrLocked
		}
		if ok, e := tx.Get("partial/peer", &partial{}); ok || e != nil {
			return history.ErrLocked
		}
		return nil
	}); err != nil {
		t.Fatal("completed file or checkpoint", err)
	}
}

func TestResumeRejectsInvalidOffsetsAndChangedOffers(t *testing.T) {
	a, b := privateHub(t), privateHub(t)
	addQueued(t, a, "input.bin", bytes.Repeat([]byte("a"), Chunk*3))
	x, y := a.Attach("peer"), b.Attach("peer")
	offer := x.Next()
	y.Receive(offer)
	b.Answer(1, true)
	x.Receive(y.Next())
	y.Receive(x.Next())
	x.Close()
	y.Close()
	for i := range 2 {
		x = a.Attach("peer")
		o := x.Next()
		if o == nil {
			t.Fatal("missing offer")
		}
		if i == 0 {
			o.Resume = false
		} else {
			o.Name = "changed.bin"
		}
		y = b.Attach("peer")
		y.Receive(o)
		b.Answer(i+2, true)
		if ack := y.Next(); ack == nil || ack.Offset != 0 {
			t.Fatal("resumed mismatched offer", ack)
		}
		x.Close()
		y.Close()
	}
	x = a.Attach("peer")
	defer x.Close()
	x.Next()
	x.Receive(&Packet{Op: "accept", ID: offer.ID, Offset: Chunk, Digest: strings.Repeat("0", 64)})
	if p := x.Next(); p == nil || p.Op != "cancel" {
		t.Fatal("bad prefix accepted")
	}
}

func TestPasteRequiresPreviewAndImageGate(t *testing.T) {
	h := privateHub(t)
	for _, valid := range []bool{false, true} {
		data := []byte("bad")
		if valid {
			data = append(sample(t, "png", 2, 3), "sensitive-trailer"...)
		}
		read, err := h.PreparePNG(func() ([]byte, error) { return data, nil })
		if err != nil {
			t.Fatal(err)
		}
		read()
		if h.Previewing() != valid || !strings.Contains(h.Queue(), "No queued") {
			t.Fatal(h.Status())
		}
	}
	if !strings.Contains(h.Status(), "\n") || bytes.Contains(h.active.data, []byte("sensitive-trailer")) {
		t.Fatal("clipboard preview or sanitization failed")
	}
	if err := h.Confirm(); err != nil || !strings.Contains(h.Queue(), "clipboard.png") {
		t.Fatal(h.Status(), err)
	}
}

func TestQueueCleanupBlocksNewCommit(t *testing.T) {
	h := privateHub(t)
	addQueued(t, h, "first", []byte("1"))
	addQueued(t, h, "second", []byte("2"))
	read, err := h.prepare(func(string, int) (draft, error) { return fileDraft("third", []byte("3"), false) })
	if err != nil {
		t.Fatal(err)
	}
	read()
	h.outgoing().clearFailed = true
	if h.Confirm() != errQueueCleanup || h.CancelQueued(2) != errQueueCleanup {
		t.Fatal("rewrote terminal head")
	}
	h.CancelPreview()
	if _, err := h.Prepare("ignored"); err != errQueueCleanup {
		t.Fatal("allowed another draft", err)
	}
	if err := h.CancelQueued(1); err != nil {
		t.Fatal(err)
	}
	if h = reloadQueue(t, h); h.outgoing().number != 2 || len(h.waiting) != 0 {
		t.Fatal("unexpected persisted queue")
	}
}
