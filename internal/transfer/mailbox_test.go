package transfer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

func TestMailReceiveRetriesStorageFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "private.db")
	pass := []byte("test passphrase")
	vault, err := history.Create(path, pass, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture")
	p := Packet{Op: "offer", ID: strings.Repeat("a", 32), Name: "valid.txt", Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.MailOffer(ctx, p); err != context.Canceled || h.Incoming() {
		t.Fatal("cancelled poll published a new invitation", err)
	}
	if _, err := h.MailOffer(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	h.Answer(1, true)
	if err := vault.Close(); err != nil {
		t.Fatal(err)
	}
	if answer, err := h.MailReceive(p, data); err == nil || answer != "" || h.Incoming() {
		t.Fatal("not retryable", answer, err)
	}
	h.vault, _, err = history.Unlock(path, pass, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.vault.Close()
	if answer, err := h.MailOffer(t.Context(), p); err != nil || answer != "accept" {
		t.Fatal("consent lost", answer, err)
	}
	if answer, err := h.MailReceive(p, data); err != nil || answer != "done" {
		t.Fatal(answer, err)
	}
}

func TestHostedOfferExpiresOnLiveLink(t *testing.T) {
	for _, upload := range []bool{true, false} {
		dir := t.TempDir()
		vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer vault.Close()
		h := Archived(dir, vault, false)
		if err := h.Focus("peer"); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "file")
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		work, err := h.Prepare(path)
		if err != nil {
			t.Fatal(err)
		}
		work()
		h.Confirm()
		p, _, err := h.MailUpload(0)
		if err != nil || p.ID == "" {
			t.Fatal(err)
		}
		link := h.Attach("peer")
		defer link.Close()
		if link.Next() != nil {
			t.Fatal("invited during upload")
		}
		if upload {
			if err := h.MailResult(p.ID, "Queued", time.Now().Unix()+60); err != nil {
				t.Fatal(err)
			}
		}
		h.EndUpload(p.ID)
		if upload {
			if link.Next() != nil {
				t.Fatal("premature invitation")
			}
			h.active.hosted = time.Now().Unix() - 1
		}
		offer := link.Next()
		if offer == nil || offer.ID != p.ID || offer.Op != "offer" || link.Next() != nil {
			t.Fatal("expected one original offer", offer)
		}
		link.Receive(&Packet{ID: p.ID, Op: "accept"})
		if chunk := link.Next(); chunk == nil || string(chunk.Data) != "fixture" {
			t.Fatal("missing archived bytes")
		}
	}
}

func TestDirectRetryOfMailboxInvitation(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	for _, accepted := range []bool{false, true} {
		h := Archived(dir, vault, false)
		peer := fmt.Sprint("peer-", accepted)
		if err := h.Focus(peer); err != nil {
			t.Fatal(err)
		}
		link := h.Attach(peer)
		data := []byte("fixture")
		p := Packet{Op: "offer", ID: strings.Repeat("b", 32), Name: "file.txt", Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
		if _, err := h.MailOffer(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		if accepted {
			h.Answer(1, true)
		}
		changed := p
		changed.Name = "other.txt"
		link.Receive(&changed)
		if reply := link.Next(); reply != nil && reply.Op == "accept" {
			t.Fatal("changed offer inherited consent")
		}
		link.Receive(&p)
		if !accepted {
			if !link.Pending() || link.Next() != nil {
				t.Fatal("pending invitation did not move to direct link")
			}
			h.Answer(1, true)
		}
		if reply := link.Next(); reply == nil || reply.Op != "accept" || reply.ID != p.ID {
			t.Fatal("direct retry lost consent", reply)
		}
		link.Receive(&Packet{ID: p.ID, Op: "data", Data: data})
		if reply := link.Next(); reply == nil || reply.Op != "done" {
			t.Fatal("direct retry did not finish", reply)
		}
		if answer, err := h.MailOffer(t.Context(), p); err != nil || answer != "done" {
			t.Fatal("late mailbox copy was not deduplicated", answer, err)
		}
		link.Close()
	}
}

func TestDirectRetryDuringMailboxCommit(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	link := h.Attach("peer")
	defer link.Close()
	data := []byte("fixture")
	p := Packet{Op: "offer", ID: strings.Repeat("c", 32), Name: "file.txt", Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	if _, err := h.MailOffer(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	h.Answer(1, true)
	// Hold the writer while the confirmed attachment enters the saving phase.
	result := make(chan string, 1)
	err = vault.Update(func(*history.Tx) error {
		go func() {
			answer, err := h.MailReceive(p, data)
			if err != nil {
				answer = err.Error()
			}
			result <- answer
		}()
		deadline := time.Now().Add(5 * time.Second)
		for {
			h.mu.Lock()
			j := h.active
			saving := j != nil && j.peers[j.remote].phase == phaseSaving
			h.mu.Unlock()
			if saving {
				break
			}
			if time.Now().After(deadline) {
				return history.ErrLocked
			}
			time.Sleep(time.Millisecond)
		}
		link.Receive(&p)
		if link.Next() != nil {
			return history.ErrLocked
		}
		h.ClearMailPreview()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if answer := <-result; answer != "done" {
		t.Fatal(answer)
	}
	if reply := link.Next(); reply == nil || reply.Op != "done" || reply.ID != p.ID || link.Next() != nil {
		t.Fatal("direct retry did not receive the committed decision", reply)
	}
}

func TestHostedOfferStopsAfterDecision(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	path := filepath.Join(dir, "send.txt")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"staged", "sent", "delete failed"} {
		h := Archived(dir, vault, false)
		if err := h.Focus(stage); err != nil {
			t.Fatal(err)
		}
		read, err := h.Prepare(path)
		if err != nil {
			t.Fatal(err)
		}
		read()
		h.Confirm()
		id := h.active.offer.ID
		if err := h.MailResult(id, "Queued", time.Now().Unix()-1); err != nil {
			t.Fatal(err)
		}
		l := h.Attach(stage)
		if stage != "staged" {
			if offer := l.Next(); offer == nil || offer.Op != "offer" {
				t.Fatal("missing offer")
			}
		}
		if stage == "delete failed" {
			if err := vault.Close(); err != nil {
				t.Fatal(err)
			}
			l.Receive(&Packet{ID: id, Op: "done"})
			if !strings.Contains(h.Status(), "disk") {
				t.Error("queue failure was hidden")
			}
		} else if err := h.MailResult(id, "Delivered", 0); err != nil {
			t.Fatal(err)
		}
		if stage == "sent" {
			if p := l.Next(); p == nil || p.ID != id || p.Op != "cancel" {
				t.Error("direct invitation not withdrawn")
			}
		}
		if p := l.Next(); p != nil {
			t.Errorf("%s: emitted stale %s after decision", stage, p.Op)
		}
		l.Close()
	}
}

func TestDurableOfferAfterPendingReply(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	l := h.Attach("peer")
	defer l.Close()
	p := Packet{Op: "offer", ID: strings.Repeat("a", 32), Digest: strings.Repeat("b", 64), Name: "first", Size: 1}
	l.Receive(&p)
	h.Answer(1, false)
	if answer, err := h.MailOffer(t.Context(), p); err != nil || answer != "cancel" {
		t.Fatal("mailbox missed direct decision", answer, err)
	}
	path := filepath.Join(dir, "second")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	h.Confirm()
	if reply := l.Next(); reply == nil || reply.Op != "cancel" || reply.ID != p.ID {
		t.Fatal("new offer overwrote the previous decision", reply)
	}
	offer := l.Next()
	if offer == nil || offer.Op != "offer" || offer.Name != "second" || l.Next() != nil {
		t.Fatal("queued offer stranded behind a reply or sent twice", offer)
	}
	if h.MailResult(offer.ID, "unknown", 0) == nil || h.MailResult(offer.ID, "Queued", 0) == nil {
		t.Fatal("invalid mailbox state accepted")
	}
	l.Close()
	reconnected := h.Attach("peer")
	defer reconnected.Close()
	if retry := reconnected.Next(); retry == nil || retry.ID != offer.ID || retry.Op != "offer" {
		t.Fatal("disconnect lost durable offer", retry)
	}
	h.Cancel()
	if reply := reconnected.Next(); reply == nil || reply.Op != "cancel" || reconnected.Next() != nil {
		t.Fatal("cancelled offer retried", reply)
	}
}

func TestOfflineCancellationFailureBlocksRetry(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "file")
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	h.Confirm()
	if err := vault.Close(); err != nil {
		t.Fatal(err)
	}
	h.Cancel()
	l := h.Attach("peer")
	defer l.Close()
	if !strings.Contains(h.Status(), "disk") || l.Next() != nil {
		t.Fatal("failed cancellation silently retried", h.Status())
	}
	if _, data, err := h.MailUpload(0); data != nil || err != nil {
		t.Fatal("failed cancellation attempted upload", err)
	}
}

func TestCrossedHostedOffers(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	h := Archived(dir, vault, false)
	if err := h.Focus("peer"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sample")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	h.Confirm()
	out, _, err := h.MailUpload(0)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.MailResult(out.ID, "Queued", time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	h.EndUpload(out.ID)
	in := out
	in.ID = strings.Repeat("c", 32)
	if _, err = h.MailOffer(t.Context(), in); err != nil || !h.Incoming() {
		t.Fatal("incoming offer blocked", err)
	}
	if err = h.MailResult(out.ID, "Delivered", 0); err != nil || !h.Incoming() {
		t.Fatal("receipt displaced invitation", err)
	}
	h.Answer(1, false)
	if h.active != nil {
		t.Fatal("completed offer revived")
	}
	if got, e := h.MailOffer(t.Context(), in); e != nil || got != "cancel" {
		t.Fatal("decision lost", got, e)
	}
}

func TestOldQueuePreservesHostedReplica(t *testing.T) {
	j := &job{number: 1, confirmed: true, created: time.Now().Add(-8 * 24 * time.Hour).UnixMilli(), hosted: time.Now().Add(time.Hour).Unix(), offer: Packet{ID: "file"}}
	h := &Hub{vault: &history.Store{}, scope: "peer", active: j}
	if p, data, err := h.MailReplica(0, "file"); p.ID != "file" || data != nil || err != nil {
		t.Fatal("live replica incorrectly withdrawn", p, err)
	}
	if !h.MailPending("file") {
		t.Fatal("lost offer")
	}
}
