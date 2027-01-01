package transfer

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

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
