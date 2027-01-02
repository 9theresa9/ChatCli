package history

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Each archive pointer lives in the same transaction as the message or
// attachment index. Sync ciphertext before publishing the pointer. Interrupted
// writes are unreachable; never truncate an existing file to repair a tail.
type Ref struct {
	Path   string
	Offset int64
	Length int
}
type shard struct {
	file *os.File
	path string
	size int64
}

// Tx and its key access are valid only within the View or Update callback.
// Use the supplied Tx rather than re-entering Store from a transaction.
type Tx struct {
	s      *Store
	bucket *bolt.Bucket
	writes map[string]*shard
}

func (s *Store) View(fn func(*Tx) error) error {
	return s.db.View(func(b *bolt.Tx) error {
		return fn(&Tx{s: s, bucket: b.Bucket([]byte(bucket))})
	})
}
func (s *Store) Update(fn func(*Tx) error) error {
	return s.db.Update(func(b *bolt.Tx) error {
		t := &Tx{s: s, bucket: b.Bucket([]byte(bucket)), writes: make(map[string]*shard)}
		defer t.close()
		if e := fn(t); e != nil {
			return e
		}
		for group, w := range t.writes {
			if e := w.file.Sync(); e != nil {
				return e
			}
			if e := w.file.Close(); e != nil {
				return e
			}
			delete(t.writes, group)
			if strings.HasSuffix(group, "/Chat") {
				if e := t.Put("head/"+group, Ref{Path: w.path, Offset: w.size}); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func (t *Tx) close() {
	for _, w := range t.writes {
		w.file.Close()
	}
}
func (t *Tx) key(label string) []byte {
	mac := hmac.New(sha256.New, t.s.key)
	mac.Write([]byte("ChatCli/catalog/v1/" + label))
	return append([]byte("aux/"), mac.Sum(nil)...)
}
func (t *Tx) Put(label string, v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	defer clear(raw)
	key := t.key(label)
	return t.bucket.Put(key, seal(t.s.key, string(key), raw))
}
func (t *Tx) Get(label string, v any) (bool, error) {
	key := t.key(label)
	cipher := t.bucket.Get(key)
	if cipher == nil {
		return false, nil
	}
	raw, e := open(t.s.key, string(key), cipher)
	if e != nil {
		return false, e
	}
	defer clear(raw)
	if json.Unmarshal(raw, v) != nil {
		return false, ErrLocked
	}
	return true, nil
}
func (t *Tx) Remove(label string) error { return t.bucket.Delete(t.key(label)) }
func (t *Tx) root() (*os.Root, error)   { return os.OpenRoot(filepath.Dir(t.s.db.Path())) }
func (t *Tx) writer(group string) (*shard, error) {
	if t.writes == nil {
		return nil, ErrLocked
	}
	if w := t.writes[group]; w != nil {
		return w, nil
	}
	root, e := t.root()
	if e != nil {
		return nil, e
	}
	defer root.Close()
	dir := ""
	for _, part := range strings.Split(group, "/") {
		dir = filepath.Join(dir, part)
		if e = root.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
			return nil, e
		}
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, ErrLocked
		}
	}
	var head Ref
	ok, e := t.Get("head/"+group, &head)
	if e != nil {
		return nil, e
	}
	if ok && head.Offset < 16<<20 {
		p := filepath.FromSlash(head.Path)
		st, e := root.Lstat(p)
		if e != nil || !st.Mode().IsRegular() || st.Size() < head.Offset {
			return nil, ErrLocked
		}
		if st.Size() == head.Offset {
			f, e := root.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0600)
			if e != nil {
				return nil, e
			}
			w := &shard{f, head.Path, head.Offset}
			t.writes[group] = w
			return w, nil
		}
	}
	var id [16]byte
	rand.Read(id[:])
	path := group + "/" + hex.EncodeToString(id[:]) + ".enc"
	f, e := root.OpenFile(filepath.FromSlash(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	w := &shard{f, path, 0}
	t.writes[group] = w
	return w, nil
}
func (r Ref) aad() string { return "archive/v1/" + r.Path + "/" + strconv.FormatInt(r.Offset, 10) }
func (t *Tx) Archive(sent bool, kind string, data []byte) (Ref, error) {
	if kind != "Chat" && kind != "Pictures" && kind != "Files" {
		return Ref{}, ErrLocked
	}
	direction := "Received"
	if sent {
		direction = "Sent"
	}
	group := "data/" + time.Now().Format("060102") + "/" + direction + "/" + kind
	w, e := t.writer(group)
	if e != nil {
		return Ref{}, e
	}
	r := Ref{Path: w.path, Offset: w.size}
	buf := seal(t.s.key, r.aad(), data)
	n, e := w.file.Write(buf)
	if e != nil {
		return Ref{}, e
	}
	if n != len(buf) {
		return Ref{}, io.ErrShortWrite
	}
	w.size += int64(n)
	r.Length = n
	return r, nil
}
func (t *Tx) Read(r Ref) ([]byte, error) {
	if r.Length < 40 || r.Length > (8<<20)+40 || r.Offset < 0 || !strings.HasPrefix(r.Path, "data/") {
		return nil, ErrLocked
	}
	root, e := t.root()
	if e != nil {
		return nil, e
	}
	defer root.Close()
	path := filepath.FromSlash(r.Path)
	st, e := root.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return nil, ErrLocked
	}
	f, e := root.Open(path)
	if e != nil {
		return nil, ErrLocked
	}
	defer f.Close()
	buf := make([]byte, r.Length)
	if _, e = f.ReadAt(buf, r.Offset); e != nil {
		return nil, ErrLocked
	}
	return open(t.s.key, r.aad(), buf)
}

type Attachment struct {
	Number     int
	Name, Peer string
	Sent       bool
	Size       int
	Ref        Ref
}

func (t *Tx) FileCount(scope string) (int, error) {
	var n int
	_, e := t.Get("files/"+scope, &n)
	return n, e
}
func (t *Tx) AddFile(scope, peer, name string, sent, image bool, data []byte) (int, error) {
	n, e := t.FileCount(scope)
	if e != nil {
		return 0, e
	}
	kind := "Files"
	if image {
		kind = "Pictures"
	}
	ref, e := t.Archive(sent, kind, data)
	if e != nil {
		return 0, e
	}
	n++
	key := fmt.Sprintf("file/%s/%d", scope, n)
	if ok, e := t.Get(key, &Attachment{}); e != nil || ok {
		return 0, ErrLocked
	}
	if e = t.Put(key, Attachment{n, name, peer, sent, len(data), ref}); e != nil {
		return 0, e
	}
	return n, t.Put("files/"+scope, n)
}
func (t *Tx) Info(scope string, n int) (Attachment, error) {
	var a Attachment
	ok, e := t.Get(fmt.Sprintf("file/%s/%d", scope, n), &a)
	if e != nil {
		return a, e
	}
	if !ok {
		return a, errors.New("file not found")
	}
	return a, nil
}

var ErrFileDeleted = errors.New("deleted file")

func (t *Tx) File(scope string, n int) (Attachment, []byte, error) {
	a, e := t.Info(scope, n)
	if e != nil {
		return a, nil, e
	}
	if a.Name == "" {
		return a, nil, ErrFileDeleted
	}
	b, e := t.Read(a.Ref)
	if len(b) != a.Size {
		return a, nil, ErrLocked
	}
	return a, b, e
}
