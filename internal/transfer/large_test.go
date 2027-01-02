package transfer

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLargeNegotiatedResumeAndExport(t *testing.T) {
	a, b := privateHub(t), privateHub(t)
	size := Limit + Chunk + 31
	limit := "32"
	if os.Getenv("CHATCLI_TEST_LARGE") == "64" {
		size = maxLarge
		limit = "64"
	}
	path := filepath.Join(a.dir, "large.bin")
	src, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("private data"), Chunk/12)
	digest := sha256.New()
	for off := 0; off < size; off += Chunk {
		if _, err = io.MultiWriter(src, digest).Write(payload[:min(Chunk, size-off)]); err != nil {
			t.Fatal(err)
		}
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := a.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if a.Previewing() {
		t.Fatal("exceeded default")
	}
	a.Policy("/filelimit", limit)
	read, err = a.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.Confirm(); err != nil {
		t.Fatal(err, a.Status())
	}
	if _, buf, err := a.MailUpload(0); err != nil || len(buf) != 0 {
		t.Fatal("large file forwarded", err)
	}
	x, y := a.Attach("peer"), b.Attach("peer")
	probe := x.Next()
	if probe == nil || probe.Op != "limits" || probe.Name != "" || probe.Size != 0 {
		t.Fatal("metadata before negotiation")
	}
	y.Receive(probe)
	x.Receive(y.Next())
	if x.Next() != nil || b.Incoming() {
		t.Fatal("default receiver accepted")
	}
	x.Close()
	y.Close()
	b.Policy("/filelimit", "64")
	connect := func() {
		x, y = a.Attach("peer"), b.Attach("peer")
		y.Receive(x.Next())
		x.Receive(y.Next())
		y.Receive(x.Next())
		if !b.Incoming() || x.Next() != nil || y.Next() != nil {
			t.Fatal("offer or consent", a.Status(), b.Status())
		}
		b.Answer(1, true)
	}
	connect()
	x.Receive(y.Next())
	for range 19 {
		y.Receive(x.Next())
	}
	x.Close()
	y.Close()
	a, b = reloadQueue(t, a), reloadQueue(t, b)
	connect()
	ack := y.Next()
	if ack == nil || ack.Offset != Chunk*19 || len(ack.Digest) != 64 {
		t.Fatal("resume", ack, b.Status())
	}
	x.Receive(ack)
	var peak uint64
	if size == maxLarge {
		runtime.GC()
	} // Exclude unlock KDF buffers from the optional sample.
	for start := ack.Offset; start < size; start += Chunk {
		p := x.Next()
		if p == nil || p.Offset != start || p.Op != "data" {
			t.Fatal("offset", start, a.Status(), b.Status())
		}
		y.Receive(p)
		if size == maxLarge && start%blockSize == 0 {
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			peak = max(peak, mem.HeapAlloc)
		}
		if len(a.active.peers[x].large.block) > blockSize {
			t.Fatal("send block grew")
		}
		if cap(a.active.data) > blockSize || b.active != nil && cap(b.active.data) > blockSize {
			t.Fatal("whole-file buffer")
		}
		if b.active != nil && cap(b.active.peers[y].large.block) > blockSize {
			t.Fatal("receive block grew")
		}
	}
	if peak != 0 {
		t.Logf("64 MiB resumed transfer, sampled Go heap peak %d KiB", peak>>10)
	}
	x.Receive(y.Next())
	x.Close()
	y.Close()
	if len(a.waiting) != 0 || a.active != nil || b.active != nil {
		t.Fatal("incomplete")
	}
	exported := b.Catalog("/export", "1", true)
	f, err := os.Open(strings.TrimPrefix(exported, "Plaintext exported: "))
	if err != nil {
		t.Fatal(exported)
	}
	result := sha256.New()
	n, err := io.Copy(result, f)
	f.Close()
	if n != int64(size) || err != nil || !bytes.Equal(result.Sum(nil), digest.Sum(nil)) {
		t.Fatal(n, err)
	}
	if !strings.Contains(b.Delete("1 confirm"), "removed") {
		t.Fatal("delete")
	}
	if e := b.vault.View(func(tx *history.Tx) error {
		var used int
		if _, err := tx.Get(usageKey, &used); err != nil || used != 0 {
			return history.ErrLocked
		}
		return nil
	}); e != nil {
		t.Fatal("quota not released")
	}
}

func TestLargeQuotaAndBoundedPolicy(t *testing.T) {
	h := privateHub(t)
	for _, n := range []string{"9", "65", "-1"} {
		if !strings.Contains(h.Policy("/filelimit", n), "Use") {
			t.Fatal(n)
		}
	}
	if err := h.vault.Update(func(tx *history.Tx) error { return reserve(tx, largeQuota) }); err != nil {
		t.Fatal(err)
	}
	if _, err := h.stageLarge("peer", Packet{Size: Limit + 1}, false); err != errQuota {
		t.Fatal(err)
	}
	now := time.Now()
	s := stream{started: now.Add(-time.Second), from: 1024, offset: 2048}
	if got := s.progress(4096, now); !strings.Contains(got, "1.0 KiB/s ETA 2s") {
		t.Fatal(got)
	}
}

func TestFolderFilterAndExpiry(t *testing.T) {
	h := privateHub(t)
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read, err := h.PrepareFolder("'" + dir + "'")
	if err != nil {
		t.Fatal(err)
	}
	read()
	if !strings.Contains(h.Status(), "Queue all 2") || !strings.Contains(h.Queue(), "No queued") {
		t.Fatal(h.Status())
	}
	if err := h.Confirm(); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	if !strings.Contains(h.Catalog("/files", "type:file peer:peer date:"+today, true), "a.txt") || strings.Contains(h.Catalog("/files", "type:picture", true), "a.txt") {
		t.Fatal("filters")
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	read, err = h.PrepareFolder("'" + dir + "'")
	if err != nil {
		t.Fatal(err)
	}
	read()
	if h.Previewing() {
		t.Fatal("nested batch accepted")
	}
	if !strings.Contains(h.Policy("/fileexpiry", "1"), "confirm") {
		t.Fatal("missing consent")
	}
	h.Policy("/fileexpiry", "1 confirm")
	future := time.Now().AddDate(0, 0, 2)
	if err := h.expireFiles(future); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		if err := h.CancelQueued(n); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.Catalog("/files", fmt.Sprint(n), true), ".txt") {
			t.Fatal("expired pending")
		}
	}
	if err := h.expireFiles(future.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.Catalog("/files", "", true), "[deleted]") {
		t.Fatal("not expired")
	}
}

func TestLargeCancellationAndLegacyAdmission(t *testing.T) {
	h := privateHub(t)
	p := Packet{ID: strings.Repeat("a", 32), Op: "offer", Name: "notes.bin", Size: Limit + 1, Digest: strings.Repeat("b", 64), Resume: true}
	l := h.Attach("peer")
	defer l.Close()
	l.Receive(&p)
	if h.Incoming() || l.Next().Op != "cancel" {
		t.Fatal("unadvertised larger file accepted")
	}
	h.Policy("/filelimit", "32")
	l.Receive(&p)
	if !h.Incoming() {
		t.Fatal("missing invitation")
	}
	h.Answer(1, true)
	ack := l.Next()
	if ack == nil || ack.Op != "accept" {
		t.Fatal("consent")
	}
	l.Receive(&Packet{ID: p.ID, Op: "data", Data: make([]byte, Chunk)})
	h.Cancel()
	if err := h.vault.View(func(tx *history.Tx) error {
		var used int
		if _, err := tx.Get(usageKey, &used); err != nil || used != 0 {
			return history.ErrLocked
		}
		return nil
	}); err != nil {
		t.Fatal("cancelled receiver kept quota")
	}
	if validOffer(p) {
		t.Fatal("legacy relay accepted larger payload")
	}
	p.Name = "unsafe.png"
	if validLarge(p) {
		t.Fatal("picture allocation gate bypassed")
	}
}

func TestLargeRejectsShortIntermediateChunk(t *testing.T) {
	h := privateHub(t)
	h.Policy("/filelimit", "32")
	l := h.Attach("peer")
	defer l.Close()
	p := Packet{ID: strings.Repeat("a", 32), Op: "offer", Name: "notes.bin", Size: Limit + 1, Digest: strings.Repeat("b", 64), Resume: true}
	l.Receive(&p)
	h.Answer(1, true)
	if ack := l.Next(); ack == nil || ack.Op != "accept" {
		t.Fatal("missing initial acceptance")
	}
	l.Receive(&Packet{ID: p.ID, Op: "data", Data: make([]byte, Chunk-1)})
	if reply := l.Next(); reply == nil || reply.Op != "cancel" {
		t.Fatal("short non-final block admitted")
	}
	if err := h.vault.View(func(tx *history.Tx) error {
		var f largeFile
		if exists, err := tx.Get(streamSlot(h.scope, false), &f); err != nil || exists {
			return history.ErrLocked
		}
		return nil
	}); err != nil {
		t.Fatal("saved a misaligned checkpoint", err)
	}
}
