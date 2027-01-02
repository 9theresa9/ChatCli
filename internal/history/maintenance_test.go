package history

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceMessageAndAudit(t *testing.T) {
	dir := t.TempDir()
	s, e := Create(filepath.Join(dir, "room.db"), []byte("test passphrase"), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Index(nil); e != nil {
		t.Fatal(e)
	}
	if e = s.AppendBatch([]Entry{{Author: "Alice", Seq: 1, Self: true, Data: []byte("secret")}}); e != nil {
		t.Fatal(e)
	}
	if e = s.Update(func(tx *Tx) error { return tx.ReplaceMessage(2, []byte("deleted")) }); e == nil {
		t.Fatal("created out-of-range record")
	}
	if e = s.Update(func(tx *Tx) error { return tx.ReplaceMessage(1, []byte("deleted")) }); e != nil {
		t.Fatal(e)
	}
	if s.Check(0, "Alice", 1) != nil || s.LocalSeq() != 1 {
		t.Fatal("slot changed")
	}
	if e = s.Range(0, 1, func(_ int, raw []byte) error {
		if string(raw) != "deleted" {
			return ErrLocked
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	var info Attachment
	if e = s.Update(func(tx *Tx) error {
		n, err := tx.AddFile("room", "Alice", "photo", true, false, []byte("data"))
		if err != nil {
			return err
		}
		info, err = tx.Info("room", n)
		return err
	}); e != nil {
		t.Fatal(e)
	}
	if e = s.Audit(); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(dir, info.Ref.Path)); e != nil {
		t.Fatal(e)
	}
	if e = s.Audit(); e == nil {
		t.Fatal("missing attachment undetected")
	}
}

func TestEncryptedBackupRestore(t *testing.T) {
	src := t.TempDir()
	backup := filepath.Join(t.TempDir(), "archive")
	dir := filepath.Join(src, "rooms", "99")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	key := []byte("test backup phrase")
	path := filepath.Join(dir, "room.db")
	s, err := Create(path, []byte("room passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Index(nil); err != nil {
		t.Fatal(err)
	}
	message := bytes.Repeat([]byte("sample"), backupChunk)
	if err = s.Update(func(tx *Tx) error {
		_, e := tx.AddFile("room", "Alice", "file", true, false, message)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	label := []byte("private display name")
	for _, file := range []string{"companion.name", "unrelated"} {
		if err := os.WriteFile(filepath.Join(src, file), label, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = Backup(src, backup, key); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(backup)
	if err != nil || bytes.Contains(data, key) || bytes.Contains(data, label) || bytes.Contains(data, []byte("room.db")) {
		t.Fatal("leaked metadata", err)
	}
	restored := filepath.Join(t.TempDir(), "restored")
	if Restore(restored, backup, []byte("wrong pass")) == nil {
		t.Fatal("accepted wrong backup key")
	}
	if err = Restore(restored, backup, key); err != nil {
		t.Fatal(err)
	}
	if Restore(restored, backup, key) == nil {
		t.Fatal("overwrote data directory")
	}
	if _, err = os.Stat(filepath.Join(restored, "unrelated")); !os.IsNotExist(err) {
		t.Fatal("included unrelated file")
	}
	if got, e := os.ReadFile(filepath.Join(restored, "companion.name")); e != nil || !bytes.Equal(got, label) {
		t.Fatal("lost profile")
	}
	db, _, err := Unlock(filepath.Join(restored, "rooms", "99", "room.db"), []byte("room passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.View(func(tx *Tx) error {
		_, b, e := tx.File("room", 1)
		if e != nil || !bytes.Equal(b, message) {
			return ErrLocked
		}
		return nil
	}); err != nil {
		t.Fatal("failed to recover archived file", err)
	}
	for _, raw := range [][]byte{data[:len(data)-1], append(data, 0)} {
		if err := os.WriteFile(backup, raw, 0600); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(t.TempDir(), "new")
		if Restore(dst, backup, key) == nil {
			t.Fatal("accepted invalid final frame")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatal("published partial restore")
		}
	}
}

func TestBackupRejectsLinksAndUnsafePaths(t *testing.T) {
	for _, name := range []string{"../private.db", "/room.db", "rooms/0/room.db", "rooms/2/../../private.db", "Exports/photo", "device.key"} {
		if archivePath.MatchString(name) {
			t.Fatalf("allowed %q", name)
		}
	}
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "data")); err != nil {
		t.Skip(err)
	}
	if Backup(dir, filepath.Join(t.TempDir(), "backup"), []byte("test passphrase")) == nil {
		t.Fatal("accepted symlink")
	}
}
