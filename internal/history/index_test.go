package history

import (
	"bytes"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func newIndexed(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "room.db")
	s, e := Create(path, []byte("test passphrase"), []byte("meta"))
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Index(nil); e != nil {
		t.Fatal(e)
	}
	return s, path
}
func entry(i int) Entry {
	return Entry{Author: "masked-author", Seq: uint64(i), Self: true, Data: []byte(fmt.Sprintf("synthetic-record-%d", i))}
}
func TestEncryptedIndex(t *testing.T) {
	s, path := newIndexed(t)
	for _, i := range []int{10, 1, 257, 65537, 3} {
		if e := s.AppendBatch([]Entry{entry(i)}); e != nil {
			t.Fatal(e)
		}
	}
	if s.LocalSeq() != 65537 || s.Count() != 5 {
		t.Fatal("counter")
	}
	if e := s.AppendBatch([]Entry{entry(4), entry(10)}); e == nil || s.Count() != 5 {
		t.Fatal("partial write")
	}
	if e := s.db.Update(func(tx *bolt.Tx) error { return tx.Bucket([]byte(bucket)).Put([]byte("msg/1"), []byte("broken")) }); e != nil {
		t.Fatal(e)
	}
	s.Close()
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("masked-author")) || bytes.Contains(raw, []byte("synthetic-record")) {
		t.Fatal("plaintext")
	}
	s, _, e := Unlock(path, []byte("test passphrase"), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.Count() != 5 || s.LocalSeq() != 65537 {
		t.Fatal("reopen")
	}
	if e = s.Range(4, 5, func(i int, b []byte) error { return s.Check(i, "masked-author", 3) }); e != nil {
		t.Fatal(e)
	}
	if e = s.Range(0, 1, func(int, []byte) error { return nil }); e == nil {
		t.Fatal("tamper")
	}
}
func TestMillion(t *testing.T) {
	if os.Getenv("CHATCLI_MILLION") != "1" {
		t.Skip("opt-in")
	}
	s, path := newIndexed(t)
	const total = 1000001
	start := time.Now()
	for i := 1; i <= total; {
		batch := make([]Entry, 0, 1000)
		for len(batch) < cap(batch) && i <= total {
			batch = append(batch, entry(i))
			i++
		}
		if e := s.AppendBatch(batch); e != nil {
			t.Fatal(e)
		}
		if i%100000 == 1 {
			t.Log(i, time.Since(start))
		}
	}
	s.Close()
	info, _ := os.Stat(path)
	t.Log("build", time.Since(start), "bytes", info.Size())
	runtime.GC()
	var base, mem runtime.MemStats
	runtime.ReadMemStats(&base)
	start = time.Now()
	s, _, e := Unlock(path, []byte("test passphrase"), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	t.Log("unlock", time.Since(start))
	if s.Count() != total || s.LocalSeq() != total {
		t.Fatal("size")
	}
	for _, end := range []int{total, total - 50, 500000, 50} {
		start = time.Now()
		e = s.Range(end-50, end, func(i int, b []byte) error {
			if !bytes.Equal(b, entry(i+1).Data) {
				t.Fatal(i)
			}
			return s.Check(i, "masked-author", uint64(i+1))
		})
		if e != nil {
			t.Fatal(e)
		}
		t.Log("50 ending", end, time.Since(start))
	}
	start = time.Now()
	if e = s.AppendBatch([]Entry{entry(total + 1)}); e != nil {
		t.Fatal(e)
	}
	t.Log("append", time.Since(start))
	runtime.GC()
	runtime.ReadMemStats(&mem)
	t.Log("retained Go heap delta", int64(mem.HeapAlloc)-int64(base.HeapAlloc))
}

func TestEncryptedPageReplay(t *testing.T) {
	s, _ := newIndexed(t)
	defer s.Close()
	if e := s.AppendBatch([]Entry{entry(1)}); e != nil {
		t.Fatal(e)
	}
	var old []byte
	root := func() []byte { return []byte(nodeKey(s.dir.Roots[entry(1).Author])) }
	if e := s.db.View(func(tx *bolt.Tx) error { old = bytes.Clone(tx.Bucket([]byte(bucket)).Get(root())); return nil }); e != nil {
		t.Fatal(e)
	}
	if e := s.AppendBatch([]Entry{entry(2)}); e != nil {
		t.Fatal(e)
	}
	if e := s.db.Update(func(tx *bolt.Tx) error { return tx.Bucket([]byte(bucket)).Put(root(), old) }); e != nil {
		t.Fatal(e)
	}
	if _, _, e := s.Lookup(entry(1).Author, 2); e == nil {
		t.Fatal("replayed page")
	}
}
func TestIndexUpgradeRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "room.db")
	pass := []byte("sample key")
	s, e := Create(path, pass, []byte("meta"))
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 2; i++ {
		if e = s.Append(entry(i).Data); e != nil {
			t.Fatal(e)
		}
	}
	if s.Index(func([]byte) (Entry, error) { return entry(1), nil }) == nil {
		t.Fatal("duplicate")
	}
	s.Close()
	n := 0
	s, _, e = Unlock(path, pass, func(b []byte) error {
		n++
		if !bytes.Equal(b, entry(n).Data) {
			t.Fatal("legacy data")
		}
		return nil
	})
	if e != nil || n != 2 {
		t.Fatal(e, n)
	}
	defer s.Close()
	n = 0
	if e = s.Index(func(b []byte) (Entry, error) { n++; return entry(n), nil }); e != nil {
		t.Fatal(e)
	}
	if e = s.Check(1, entry(2).Author, 2); e != nil {
		t.Fatal(e)
	}
}
