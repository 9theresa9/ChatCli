package history

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestStorageUsage(t *testing.T) {
	dir := t.TempDir()
	const shard = "/data/260103/Sent/"
	const file = "/0123456789abcdef0123456789abcdef.enc"
	for name, size := range map[string]int{
		"private.db": 2, "room.db": 3, "rooms/99/room.db": 5, "rooms/2/room.db.precompact": 7,
		"rooms/99" + shard + "Files" + file: 11, "rooms/2" + shard + "Chat" + file: 13,
		"data/260103/Received/Pictures" + file: 17, "Exports/private.db": 19, "profile.json": 23,
		"rooms/100/room.db": 29, "data/260103/Sent/Chat/unrelated.enc": 31,
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "linux" {
		if err := os.Symlink(filepath.Join(dir, "rooms", "99"), filepath.Join(dir, "rooms", "3")); err != nil {
			t.Fatal(err)
		}
	}
	want := Usage{Databases: 10, Chat: 13, Files: 11, Pictures: 17, Rollback: 7}
	if got, err := StorageUsage(dir); err != nil || got != want {
		t.Fatalf("usage %+v, %v", got, err)
	}
}

func TestCompactEncryptedRoom(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux compaction only")
	}
	dir := t.TempDir()
	slot := filepath.Join(dir, "rooms", "99")
	if err := os.MkdirAll(slot, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(slot, "room.db")
	pass := []byte("compact passphrase")
	s, err := Create(path, pass, []byte("secret metadata"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.Index(nil); err != nil {
		t.Fatal(err)
	}
	if err = s.AppendBatch([]Entry{{Author: "a", Seq: 1, Self: true, Data: []byte("message")}}); err != nil {
		t.Fatal(err)
	}
	var ref Ref
	if err = s.Update(func(tx *Tx) error {
		var e error
		ref, e = tx.Archive(true, "Files", []byte("private data"))
		if e != nil {
			return e
		}
		return tx.Put("attachment", struct{ Ref Ref }{ref})
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := read(path)
	shard := filepath.Join(slot, ref.Path)
	raw := read(shard)
	backup := path + ".precompact"
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err = Compact(dir, 99, pass); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(path)
	if err != nil || sameFile(old, st) {
		t.Fatal("source inode retained", err)
	}
	st, err = os.Lstat(backup)
	if err != nil || sameFile(old, st) || st.Mode().Perm() != 0600 {
		t.Fatal("unsafe backup", err)
	}
	if !bytes.Equal(before, read(backup)) || !bytes.Equal(raw, read(shard)) {
		t.Fatal("backup or shard differs")
	}
	for _, name := range []string{path, backup} {
		db, meta, e := Unlock(name, pass, nil)
		if e != nil {
			t.Fatal(e)
		}
		if db.Count() != 1 || db.Check(0, "a", 1) != nil || string(meta) != "secret metadata" || db.Audit() != nil {
			t.Error("unusable database")
		}
		if e = db.Close(); e != nil {
			t.Fatal(e)
		}
	}
	if err = Compact(dir, 99, pass); err == nil || !bytes.Equal(before, read(backup)) {
		t.Fatal("backup overwrite")
	}
}

func TestCompactRejectsUnsafeInputs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux compaction only")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "private.db")
	pass := []byte("compact passphrase")
	s, err := Create(path, pass, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.Index(nil); err != nil {
		t.Fatal(err)
	}
	if err = Compact(dir, 0, pass); err == nil {
		t.Fatal("accepted busy database")
	}
	if err = s.Update(func(tx *Tx) error { return tx.Put("test", struct{ Ref Ref }{Ref{Path: "data/missing", Length: 48}}) }); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = Compact(dir, 0, []byte("wrong password")); err == nil {
		t.Fatal("accepted wrong password")
	}
	if err = Compact(dir, 0, pass); err == nil {
		t.Fatal("accepted damaged attachment")
	}
	if err = os.Symlink(path, filepath.Join(dir, "room.db")); err != nil {
		t.Fatal(err)
	}
	if err = Compact(dir, 1, pass); err == nil {
		t.Fatal("accepted symlink")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("source changed", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("unexpected artifacts", files, err)
	}
}

func TestCompactVerificationRejectsChangedValues(t *testing.T) {
	create := func() *bolt.DB {
		t.Helper()
		db, err := bolt.Open(filepath.Join(t.TempDir(), "example.db"), 0600, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err = db.Update(func(tx *bolt.Tx) error {
			b, e := tx.CreateBucket([]byte(bucket))
			if e != nil {
				return e
			}
			return b.Put([]byte("key"), []byte("original"))
		}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	src, dst := create(), create()
	if err := verifyCompact(src, dst); err != nil {
		t.Fatal(err)
	}
	if err := dst.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucket)).Put([]byte("key"), []byte("modified"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := verifyCompact(src, dst); err == nil {
		t.Fatal("changed value passed structural and content checks")
	}
}
