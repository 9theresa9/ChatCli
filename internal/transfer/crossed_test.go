package transfer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

func privateHub(t *testing.T) *Hub {
	t.Helper()
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { vault.Close() })
	if err := vault.Index(nil); err != nil {
		t.Fatal(err)
	}
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	return h
}

func queueFile(t *testing.T, h *Hub, id string) {
	t.Helper()
	path := filepath.Join(h.dir, "sample.txt")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if h.active == nil || h.active.offer.Op != "offer" {
		t.Fatal("missing file preview", h.Status())
	}
	// Fix the order before Confirm archives the offer.
	h.active.offer.ID = strings.Repeat(id, 32)
	h.Confirm()
}

func TestCrossedOffersAfterLostDecision(t *testing.T) {
	for _, op := range []string{"cancel", "done"} {
		t.Run(op, func(t *testing.T) {
			a, b := privateHub(t), privateHub(t)
			queueFile(t, a, "a")
			x, y := a.Attach("peer"), b.Attach("peer")
			y.Receive(x.Next())
			b.Answer(1, op == "done")
			if op == "done" {
				x.Receive(y.Next())
				y.Receive(x.Next())
			}
			if lost := y.Next(); lost == nil || lost.Op != op {
				t.Fatal("missing original decision", lost)
			}
			x.Close()
			y.Close()

			queueFile(t, b, "b")
			x, y = a.Attach("peer"), b.Attach("peer")
			first, second := x.Next(), y.Next()
			if first == nil || second == nil {
				t.Fatal("expected both offers on reconnect", first, second)
			}
			x.Receive(second)
			y.Receive(first)
			reply := y.Next()
			if reply == nil || reply.Op != op || reply.ID != first.ID || b.Incoming() {
				t.Fatal("expected a replay of the stored decision", reply)
			}
			x.Receive(reply)
			retry := y.Next()
			if retry == nil || retry.Op != "offer" || retry.ID != second.ID || y.Next() != nil {
				t.Fatal("expected one renewed invitation", retry)
			}
			x.Receive(retry)
			if !a.Incoming() {
				t.Fatal("reverse invitation did not reach the peer")
			}
		})
	}
}

func TestConfirmBetweenNextAndReceive(t *testing.T) {
	a, b := privateHub(t), privateHub(t)
	queueFile(t, a, "a")
	x, y := a.Attach("peer"), b.Attach("peer")
	first, empty := x.Next(), y.Next()
	// Confirm on B while its round trip with A is still in progress.
	queueFile(t, b, "b")
	x.Receive(empty)
	y.Receive(first)
	if !b.Incoming() || y.Next() != nil {
		t.Fatal("unsent local offer displaced the incoming invitation")
	}
	b.Answer(1, false)
	x.Receive(y.Next())
	x.Receive(y.Next())
	if !a.Incoming() || y.Next() != nil {
		t.Fatal("local offer did not resume once after the reply")
	}
}

func TestMailboxInvitationWithDirectOnlyFile(t *testing.T) {
	h := privateHub(t)
	queueFile(t, h, "a")
	out := h.active
	in := out.offer
	in.ID = strings.Repeat("b", 32)
	if answer, err := h.MailOffer(t.Context(), in); err != nil || answer != "" || !h.Incoming() {
		t.Fatal("direct-only file blocked the mailbox invitation", answer, err)
	}
	if _, data, err := h.MailUpload(out.number); err != nil || data != nil {
		t.Fatal("uploaded a file queued before consent", err)
	}
	out.created = time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	if _, data, err := h.MailUpload(0); err != nil || data != nil {
		t.Fatal("uploaded an expired file", err)
	}
	h.Answer(1, true)
	if reply, err := h.MailReceive(in, []byte("fixture")); err != nil || reply != "done" {
		t.Fatal("mailbox receive failed", reply, err)
	}
	link := h.Attach("peer")
	defer link.Close()
	if p := link.Next(); p == nil || p.Op != "offer" || p.ID != out.offer.ID || link.Next() != nil {
		t.Fatal("lost the direct-only file", p)
	}
}

func TestParkedUploadDuringMailboxInvitation(t *testing.T) {
	h := privateHub(t)
	queueFile(t, h, "a")
	in := h.active.offer
	in.ID = strings.Repeat("b", 32)
	if _, err := h.MailOffer(t.Context(), in); err != nil || !h.Incoming() {
		t.Fatal("missing mailbox invitation", err)
	}
	for attempt := range 2 {
		out, data, err := h.MailUpload(0)
		if err != nil || string(data) != "fixture" || out.ID == in.ID {
			t.Fatal("parked upload unavailable", attempt, err)
		}
		if h.Focus("other") == nil {
			t.Fatal("switched contacts during upload")
		}
		// Simulate a failed upload, then a successful retry while still awaiting consent.
		if attempt == 1 {
			if err := h.MailResult(out.ID, "Queued", time.Now().Add(time.Hour).Unix()); err != nil {
				t.Fatal(err)
			}
		}
		h.EndUpload(out.ID)
		if !h.Incoming() {
			t.Fatal("upload displaced the incoming invitation")
		}
	}
	h.ClearMailPreview()
	if h.active == nil || h.active.incoming || h.active.uploading || !h.active.hostedAt(time.Now()) {
		t.Fatal("clearing the preview lost the hosted send")
	}
}
