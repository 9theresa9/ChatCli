package history

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchive(t *testing.T) {
	s, path := newIndexed(t)
	dir := filepath.Dir(path)
	if e := s.AppendBatch([]Entry{entry(1), entry(2)}); e != nil {
		t.Fatal(e)
	}
	if e := s.Update(func(tx *Tx) error {
		_, e := tx.AddFile("peerA", "peerA", "隐私.png", false, true, []byte("private image body"))
		return e
	}); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, _, e := Unlock(path, []byte("test passphrase"), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.View(func(tx *Tx) error {
		_, data, e := tx.File("peerA", 1)
		if e != nil || string(data) != "private image body" {
			t.Fatal(e)
		}
		if _, _, e = tx.File("peerB", 1); e == nil {
			t.Fatal("peer leak")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	var chunks []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			t.Fatal(e)
		}
		if d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, secret := range []string{"synthetic-record", "private image", "隐私", "peerA"} {
			if bytes.Contains(b, []byte(secret)) || strings.Contains(p, secret) {
				t.Fatal("plaintext", p)
			}
		}
		if strings.Contains(p, "Sent/Chat") {
			chunks = append(chunks, p)
		}
		return nil
	})
	if len(chunks) != 1 {
		t.Fatal(chunks)
	}
	if e := os.Truncate(chunks[0], 10); e != nil {
		t.Fatal(e)
	}
	if e := s.Range(0, 1, func(int, []byte) error { return nil }); e == nil {
		t.Fatal("truncated shard")
	}
	if e := s.AppendBatch([]Entry{entry(3)}); e == nil || s.Count() != 2 {
		t.Fatal("appended after corruption")
	}
}

func TestAbortArchiveAndResume(t *testing.T) {
	s, _ := newIndexed(t)
	defer s.Close()
	if e := s.AppendBatch([]Entry{entry(1)}); e != nil {
		t.Fatal(e)
	}
	// Simulate a transaction failure after the ciphertext reached a shard.
	failed := entry(2)
	failed.OnAppend = func(*Tx) error { return os.ErrPermission }
	if e := s.AppendBatch([]Entry{failed}); e == nil || s.Count() != 1 {
		t.Fatal("partial commit")
	}
	if e := s.AppendBatch([]Entry{entry(2)}); e != nil {
		t.Fatal(e)
	}
	if e := s.Range(0, 2, func(i int, b []byte) error {
		if !bytes.Equal(b, entry(i+1).Data) {
			t.Fatal("wrong shard")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestCloseDrainsArchiveCommit(t *testing.T) {
	s, path := newIndexed(t)
	key := s.key
	started := make(chan struct{})
	resume := make(chan struct{})
	item := entry(1)
	item.OnAppend = func(tx *Tx) error {
		close(started)
		<-resume
		return tx.Put("fixture", "kept")
	}
	written := make(chan error, 1)
	go func() { written <- s.AppendBatch([]Entry{item}) }()
	select {
	case <-started:
	case err := <-written:
		t.Fatalf("append ended before commit callback: %v", err)
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	close(resume)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(key, make([]byte, len(key))) || s.Count() != 0 || s.cache != nil || s.dir.Format != 0 {
		t.Fatal("key or index survived close")
	}
	if s.CheckPass([]byte("test passphrase")) || s.Update(func(*Tx) error { return nil }) == nil {
		t.Fatal("closed store accepted work")
	}
	reopened, _, err := Unlock(path, []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Check(0, item.Author, item.Seq); err != nil {
		t.Fatal(err)
	}
	var got string
	err = reopened.View(func(tx *Tx) error { _, err := tx.Get("fixture", &got); return err })
	if err != nil || got != "kept" {
		t.Fatalf("lost transaction: %q %v", got, err)
	}
}

func TestCloseDuringArchiveRead(t *testing.T) {
	s, _ := newIndexed(t)
	if err := s.Update(func(tx *Tx) error { return tx.Put("fixture", "value") }); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	var got string
	err := s.View(func(tx *Tx) error {
		go func() { closed <- s.Close() }()
		_, err := tx.Get("fixture", &got)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := <-closed; closeErr != nil || got != "value" {
		t.Fatal(got, closeErr)
	}
}
