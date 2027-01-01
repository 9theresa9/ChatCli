package transfer

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSafeName(t *testing.T) {
	for _, name := range []string{"..", ".", "../x", "a/b", "a\\b", "CON.txt", "COM¹.bat", "LPT9", "nul .pdf", "x:stream", "abs.", "\x1b", "a\u202eb", "\\\\server\\share", " a", "CONOUT$", "~bad?", "x\n", "a|bad", "COM0.exe"} {
		if safeName(name) {
			t.Fatal(name)
		}
	}
	if !safeName("照片 123.png") {
		t.Fatal("name")
	}
}
func TestConsent(t *testing.T) {
	for _, mode := range []string{"decline", "cancel", "drop", "corrupt", "ok"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			dst := t.TempDir()
			path := filepath.Join(dir, "文件 1.bin")
			data := bytes.Repeat([]byte{0, 255, 1}, 8000)
			os.WriteFile(path, data, 0600)
			a, b := New(dir), New(dst)
			x, y := a.Attach("peer1"), b.Attach("peer2")
			defer x.Close()
			defer y.Close()
			work, err := a.Prepare("\"" + path + "\"")
			if err != nil {
				t.Fatal(err)
			}
			work()
			if x.Next() != nil {
				t.Fatal("before confirmation")
			}
			a.Confirm()
			offer := x.Next()
			if offer == nil || offer.Name != filepath.Base(path) || len(offer.Data) != 0 {
				t.Fatal("offer")
			}
			y.Receive(offer)
			b.Answer(999, true)
			if x.Next() != nil || y.Next() != nil {
				t.Fatal("before consent")
			}
			b.Answer(1, mode != "decline")
			x.Receive(y.Next())
			if mode == "decline" && x.Next() != nil {
				t.Fatal("decline")
			}
			if mode == "cancel" {
				b.Cancel()
				x.Receive(y.Next())
			}
			if mode == "drop" {
				y.Receive(x.Next())
				x.Close()
				y.Close()
			}
			for i := 0; i < 40; i++ {
				p := x.Next()
				if p == nil {
					break
				}
				if mode == "corrupt" && len(p.Data) > 0 {
					p.Data[0] ^= 1
				}
				y.Receive(p)
				if q := y.Next(); q != nil {
					x.Receive(q)
				}
			}
			files, _ := os.ReadDir(dst)
			if mode != "ok" && len(files) != 0 {
				t.Fatal("unexpected write")
			}
			if mode == "ok" {
				if len(files) != 0 {
					t.Fatal("implicit plaintext")
				}
				path := strings.TrimPrefix(b.Catalog("/export", "1", true), "Plaintext exported: ")
				actual, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(data, actual) || !strings.HasPrefix(path, dst) {
					t.Fatal(path, err)
				}
			}
		})
	}
}

func TestInbox(t *testing.T) {
	d := t.TempDir()
	a, e := save(d, "猫.png", []byte("first"))
	if e != nil {
		t.Fatal(e)
	}
	b, e := save(d, "猫.png", []byte("second"))
	if e != nil || a == b {
		t.Fatal("overwrite", e)
	}
	raw, _ := os.ReadFile(a)
	if string(raw) != "first" {
		t.Fatal("changed")
	}
	f, e := os.Create(filepath.Join(d, "big.bin"))
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(Limit + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if _, _, e = readSource(f.Name()); e == nil {
		t.Fatal("oversize")
	}
	other := t.TempDir()
	if os.Symlink(d, filepath.Join(other, "Exports")) != nil {
		t.Skip("no symlink support")
	}
	if _, e = save(other, "test.bin", raw); e == nil {
		t.Fatal("inbox symlink")
	}
	link := filepath.Join(d, "source")
	if os.Symlink(a, link) != nil {
		t.Fatal("link")
	}
	if _, _, e = readSource(link); e == nil {
		t.Fatal("source symlink")
	}
}
func TestImage(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(preview("猫.png", b.Bytes(), true), "猫.png") || !strings.Contains(preview("x.exe", b.Bytes(), true), "Not a supported image") {
		t.Fatal("preview format")
	}
}
func TestNoCrossLink(t *testing.T) {
	h := New(t.TempDir())
	x := h.Attach("a")
	y := h.Attach("b")
	path := filepath.Join(t.TempDir(), "name")
	os.WriteFile(path, []byte("secret"), 0600)
	work, e := h.Prepare(path)
	if e != nil {
		t.Fatal(e)
	}
	work()
	z := h.Attach("late")
	h.Confirm()
	offer := x.Next()
	if z.Next() != nil || offer == nil {
		t.Fatal("peer set")
	}
	z.Receive(&Packet{Op: "accept", ID: offer.ID})
	if x.Next() != nil || z.Next() != nil {
		t.Fatal("impersonation")
	}
	x.Close()
	y.Close()
	z.Close()
	if h.active != nil {
		t.Fatal("leaked transfer")
	}
}

func TestCancelDuringReadAndOfferTimeout(t *testing.T) {
	d := t.TempDir()
	name := filepath.Join(d, "example.bin")
	if err := os.WriteFile(name, []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	h := New(d)
	l := h.Attach("peer")
	defer l.Close()
	read, e := h.Prepare(name)
	if e != nil {
		t.Fatal(e)
	}
	h.Confirm()
	if l.Next() != nil {
		t.Fatal("unread preview sent")
	}
	h.Cancel()
	read()
	if l.Next() != nil || h.active != nil {
		t.Fatal("cancelled read became active")
	}
	read, e = h.Prepare(name)
	if e != nil {
		t.Fatal(e)
	}
	read()
	h.Confirm()
	p := l.Next()
	if p == nil {
		t.Fatal("missing offer")
	}
	h.active.peers[l].last = time.Now().Add(-2 * idle)
	if l.Next().Op != "cancel" || h.active != nil {
		t.Fatal("timeout")
	}
	l.Receive(&Packet{ID: p.ID, Op: "accept"})
	if l.Next() != nil {
		t.Fatal("late accept")
	}
}

func TestInvitationRevision(t *testing.T) {
	for _, end := range []string{"accept", "decline", "cancel", "remote", "timeout", "disconnect"} {
		t.Run(end, func(t *testing.T) {
			h := New(t.TempDir())
			var revision atomic.Uint64
			h.TrackInvitations(&revision)
			link := h.Attach("peer")
			p := &Packet{Op: "offer", ID: strings.Repeat("a", 32), Digest: strings.Repeat("b", 64), Name: "file", Size: 1}
			link.Receive(p)
			link.Receive(p)
			if !h.Incoming() || revision.Load() != 1 {
				t.Fatal("missing or duplicate notification")
			}
			switch end {
			case "accept":
				h.Answer(1, true)
			case "decline":
				h.Answer(1, false)
			case "cancel":
				h.Cancel()
			case "remote":
				link.Receive(&Packet{Op: "cancel", ID: p.ID})
			case "timeout":
				h.active.peers[link].last = time.Now().Add(-2 * idle)
				link.Next()
			case "disconnect":
				link.Close()
			}
			if h.Incoming() || revision.Load() != 2 {
				t.Fatal("stale invitation")
			}
		})
	}
}

func TestStreamTimeoutBoundaries(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		phase            streamPhase
		durable, expires bool
	}{
		{phasePending, true, true},
		{phaseWaiting, false, true},
		{phaseWaiting, true, false},
		{phaseSending, true, true},
		{phaseAwaitingAck, true, true},
		{phaseReceiving, true, true},
		{phaseSaving, false, false},
	} {
		s := stream{phase: tc.phase, last: now.Add(-idle)}
		if s.timedOut(now, tc.durable) || s.timedOut(now.Add(time.Nanosecond), tc.durable) != tc.expires {
			t.Errorf("wrong idle boundary for phase %d, durable=%t", tc.phase, tc.durable)
		}
	}
}

func TestSavingOwnsFinalDecision(t *testing.T) {
	h := New(t.TempDir())
	l := h.Attach("peer")
	p := Packet{Op: "offer", ID: strings.Repeat("a", 32), Digest: strings.Repeat("b", 64), Name: "file", Size: 1}
	l.Receive(&p)
	h.Answer(1, true)
	if reply := l.Next(); reply == nil || reply.Op != "accept" {
		t.Fatal("missing consent")
	}
	j := h.active
	j.peers[l].phase = phaseSaving
	h.Cancel()
	l.Receive(&Packet{ID: p.ID, Op: "cancel"})
	l.Close()
	if h.active != j || j.peers[l] == nil || l.Next() != nil {
		t.Fatal("cancellation displaced an in-progress save")
	}
}
