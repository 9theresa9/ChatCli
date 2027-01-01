package transfer

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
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
