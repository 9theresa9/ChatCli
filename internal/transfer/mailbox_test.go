package transfer

import (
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
	if _, err := h.MailOffer(p); err != nil {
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
	if answer, err := h.MailOffer(p); err != nil || answer != "accept" {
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
