package transfer

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogArchivePaths(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "room.db"), []byte("test password"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	paths := []string{"data/261231/Sent/Files/a.enc", "data/261230/Received/Pictures/b.enc", "", "data/261231", "data/x/Sent/Files/c.enc", "data/261332/Sent/Files/d.enc"}
	err = vault.Update(func(tx *history.Tx) error {
		for i, path := range paths {
			a := history.Attachment{Number: i + 1, Name: "file", Sent: i != 1, Ref: history.Ref{Path: path}}
			if err := tx.Put(fmt.Sprintf("file/room/%d", i+1), a); err != nil {
				return err
			}
		}
		return tx.Put("files/room", len(paths))
	})
	if err != nil {
		t.Fatal(err)
	}
	got := Archived(dir, vault, true).Catalog("/files", "", true)
	if !strings.Contains(got, "#1 261231 Sent file") || !strings.Contains(got, "#2 261230 Received file") ||
		strings.Count(got, "unknown date") != len(paths)-2 {
		t.Fatal(got)
	}
}

func TestFocusSeparatesQueuedFilesAndLinks(t *testing.T) {
	dir := t.TempDir()
	vault, err := history.Create(filepath.Join(dir, "private.db"), []byte("test password"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	h := Archived(dir, vault, false)
	if err := h.Focus("alice"); err != nil {
		t.Fatal(err)
	}
	old := h.Attach("alice")
	path := filepath.Join(dir, "alice.txt")
	if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	h.Confirm()
	id := h.active.offer.ID
	if err := h.Focus("bob"); err != nil {
		t.Fatal(err)
	}
	current := h.Attach("bob")
	if old.Next() != nil || current.Next() != nil || h.Status() != "" || h.active != nil {
		t.Fatal("alice's queued file escaped into bob's session")
	}
	if err := h.Focus("alice"); err != nil {
		t.Fatal(err)
	}
	if p := h.Attach("bob").Next(); p != nil {
		t.Fatal("late connection inherited another contact's file")
	}
	if p := h.Attach("alice").Next(); p == nil || p.ID != id {
		t.Fatal("switch discarded queued file")
	}
}

func TestFocusInvalidatesPreview(t *testing.T) {
	dir := t.TempDir()
	h := New(dir)
	old := h.Attach("alice")
	path := filepath.Join(dir, "draft.txt")
	if err := os.WriteFile(path, []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Focus("bob"); err != nil {
		t.Fatal(err)
	}
	next := h.Attach("bob")
	read()
	h.Confirm()
	if h.Status() != "" || old.Next() != nil || next.Next() != nil {
		t.Fatal("late preview crossed scopes")
	}
}
