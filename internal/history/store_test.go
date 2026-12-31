package history

import (
	"bytes"
	bolt "go.etcd.io/bbolt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "room.db")
	pass := []byte("example test phrase")
	msg := []byte("绝密消息不要落盘")
	meta := []byte("private test identity")
	s, e := Create(path, pass, meta)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Append(msg); e != nil {
		t.Fatal(e)
	}
	if e = s.Append(msg); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	disk, _ := os.ReadFile(path)
	for _, b := range [][]byte{pass, msg, meta} {
		if bytes.Contains(disk, b) {
			t.Fatal("plaintext leak")
		}
	}
	if _, _, e = Unlock(path, []byte("incorrect"), nil); e == nil {
		t.Fatal("wrong password")
	}
	n := 0
	s, m, e := Unlock(path, pass, func(v []byte) error {
		n++
		if !bytes.Equal(v, msg) {
			t.Fatal("damaged")
		}
		return nil
	})
	if e != nil || n != 2 || !bytes.Equal(m, meta) {
		t.Fatal("reopen", e)
	}
	if e = s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		a := b.Get([]byte("msg/1"))
		c := b.Get([]byte("msg/2"))
		if bytes.Equal(a, c) {
			t.Fatal("nonce reuse")
		}
		return b.Put([]byte("msg/2"), bytes.Clone(a))
	}); e != nil {
		t.Fatal(e)
	}
	s.Close()
	if _, _, e = Unlock(path, pass, nil); e == nil {
		t.Fatal("record substitution")
	}
	if _, e = Create(path, pass, meta); e == nil {
		t.Fatal("overwritten")
	}
}

// Exit without Close to exercise recovery of a committed encrypted page.
func TestRecovery(t *testing.T) {
	pass := []byte("synthetic recovery fixture")
	if path := os.Getenv("CHATCLI_TEST_CHILD_DB"); path != "" {
		s, e := Create(path, pass, []byte("sample profile"))
		if e != nil {
			t.Fatal(e)
		}
		if e = s.Append([]byte("committed message")); e != nil {
			t.Fatal(e)
		}
		os.Exit(0)
	}
	path := filepath.Join(t.TempDir(), "room.db")
	c := exec.Command(os.Args[0], "-test.run=^TestRecovery$")
	c.Env = append(os.Environ(), "CHATCLI_TEST_CHILD_DB="+path)
	if e := c.Run(); e != nil {
		t.Fatal(e)
	}
	count := 0
	s, _, e := Unlock(path, pass, func(data []byte) error {
		if string(data) == "committed message" {
			count++
		}
		return nil
	})
	if e != nil || count != 1 {
		t.Fatal("recovery", e)
	}
	s.Close()
}

func TestCheckPassWhileUnlocked(t *testing.T) {
	pass := []byte("synthetic-password")
	s, e := Create(filepath.Join(t.TempDir(), "test.db"), pass, []byte("meta"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.CheckPass([]byte("incorrect")) || !s.CheckPass(pass) {
		t.Fatal("reattach gate")
	}
	if e := s.Append([]byte("still open")); e != nil {
		t.Fatal(e)
	}
}
