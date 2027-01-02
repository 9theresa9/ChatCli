// Package history stores opaque, authenticated records. Independent catalog
// transactions use bbolt View and Update. Index operations also own the cache.
package history

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const bucket = "ChatCli/room/v1"

var ErrLocked = errors.New("Wrong passphrase or damaged history")

type Store struct {
	// Protect index state across commits, and key users outside transactions.
	mu    sync.RWMutex
	db    *bolt.DB
	file  *os.File // owned and closed by bbolt
	key   []byte
	count uint64
	dir   directory
	cache pages
}

func seal(key []byte, name string, data []byte) []byte {
	a, _ := chacha20poly1305.NewX(key)
	n := make([]byte, a.NonceSize())
	rand.Read(n)
	return a.Seal(n, n, data, []byte(bucket+"/"+name))
}
func open(key []byte, name string, data []byte) ([]byte, error) {
	a, _ := chacha20poly1305.NewX(key)
	n := a.NonceSize()
	if len(data) < n+a.Overhead() {
		return nil, ErrLocked
	}
	b, e := a.Open(nil, data[:n], data[n:], []byte(bucket+"/"+name))
	if e != nil {
		return nil, ErrLocked
	}
	return b, nil
}
func derive(pass, salt []byte) []byte { return argon2.IDKey(pass, salt, 3, 64*1024, 2, 32) }

func wrapKey(b *bolt.Bucket, pass, key []byte) error {
	salt := make([]byte, 16)
	rand.Read(salt)
	wrap := derive(pass, salt)
	defer clear(wrap)
	return b.Put([]byte("unlock"), append(salt, seal(wrap, "unlock", key)...))
}

// Create requires an absent path. Unlock must never initialize an empty or
// corrupted database. Creation publishes a fully initialized file in one link.
func Create(path string, pass, meta []byte) (*Store, error) {
	if utf8.RuneCount(pass) < 8 || len(pass) > 512 || !utf8.Valid(pass) {
		return nil, errors.New("Use at least 8 characters")
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".room-*")
	if e != nil {
		return nil, e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Close(); e != nil {
		return nil, e
	}
	db, e := bolt.Open(tmp, 0600, nil)
	if e != nil {
		return nil, e
	}
	key := make([]byte, 32)
	rand.Read(key)
	defer clear(key)
	e = db.Update(func(tx *bolt.Tx) error {
		b, e := tx.CreateBucket([]byte(bucket))
		if e != nil {
			return e
		}
		if e = wrapKey(b, pass, key); e != nil {
			return e
		}
		if e = b.Put([]byte("count"), seal(key, "count", make([]byte, 8))); e != nil {
			return e
		}
		return b.Put([]byte("meta"), seal(key, "meta", meta))
	})
	ce := db.Close()
	if e != nil {
		return nil, e
	}
	if ce != nil {
		return nil, ce
	}
	if e = os.Link(tmp, path); e != nil {
		return nil, e
	}
	s, data, e := Unlock(path, pass, nil)
	clear(data)
	return s, e
}

func sameFile(file *os.File, current os.FileInfo) bool {
	opened, err := file.Stat()
	return err == nil && current.Mode().IsRegular() && os.SameFile(opened, current)
}

// openArchive verifies the locked file itself after any wait for the lock.
// Compaction can replace the inode while another client or backup is queued.
// bbolt owns the returned descriptor and closes it with the database.
func openArchive(path string, readOnly bool) (*bolt.DB, *os.File, error) {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, nil, ErrLocked
	}
	var file *os.File
	db, e := bolt.Open(path, 0600, &bolt.Options{
		Timeout:  time.Second,
		ReadOnly: readOnly,
		OpenFile: func(name string, flags int, mode os.FileMode) (*os.File, error) {
			var err error
			file, err = os.OpenFile(name, flags&^os.O_CREATE, mode)
			if err == nil && !sameFile(file, st) {
				file.Close()
				return nil, ErrLocked
			}
			return file, err
		},
	})
	if e != nil {
		return nil, nil, errors.New("Cannot open history. Check the file and close other sessions.")
	}
	current, e := os.Lstat(path)
	if e != nil || !os.SameFile(st, current) || !sameFile(file, current) {
		db.Close()
		return nil, nil, ErrLocked
	}
	return db, file, nil
}

func Unlock(path string, pass []byte, visit func([]byte) error) (*Store, []byte, error) {
	db, file, e := openArchive(path, false)
	if e != nil {
		return nil, nil, e
	}
	s := &Store{db: db, file: file}
	var meta []byte
	e = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return ErrLocked
		}
		h := b.Get([]byte("unlock"))
		if len(h) != 88 {
			return ErrLocked
		}
		k := derive(pass, h[:16])
		defer clear(k)
		var err error
		s.key, err = open(k, "unlock", h[16:])
		if err != nil || len(s.key) != 32 {
			return ErrLocked
		}
		meta, err = open(s.key, "meta", b.Get([]byte("meta")))
		if err != nil {
			return err
		}
		c, err := open(s.key, "count", b.Get([]byte("count")))
		if err != nil {
			return err
		}
		defer clear(c)
		if len(c) != 8 {
			return s.loadDirectory(c)
		}
		s.count = binary.BigEndian.Uint64(c)
		if b.Stats().KeyN != int(s.count)+3 {
			return ErrLocked
		}
		for i := uint64(1); i <= s.count; i++ {
			name := fmt.Sprintf("msg/%d", i)
			p, err := open(s.key, name, b.Get([]byte(name)))
			if err != nil {
				return err
			}
			if visit != nil {
				err = visit(p)
			}
			clear(p)
			if err != nil {
				return ErrLocked
			}
		}
		return nil
	})
	if e != nil {
		s.Close()
		clear(meta)
		return nil, nil, ErrLocked
	}
	return s, meta, nil
}
func (s *Store) SaveMeta(meta []byte) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucket)).Put([]byte("meta"), seal(s.key, "meta", meta))
	})
}
func (s *Store) Append(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir.Format != 0 {
		return ErrLocked
	}
	i := s.count + 1
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		name := fmt.Sprintf("msg/%d", i)
		if e := b.Put([]byte(name), seal(s.key, name, data)); e != nil {
			return e
		}
		return b.Put([]byte("count"), seal(s.key, "count", binary.BigEndian.AppendUint64(nil, i)))
	})
	if err == nil {
		s.count = i
	}
	return err
}

// Close drains bbolt transactions before wiping the key. Do not hold mu
// while closing the DB: index operations may still be completing a commit.
func (s *Store) Close() error {
	err := s.db.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.key)
	s.count = 0
	s.cache = nil
	s.dir = directory{}
	return err
}

// CheckPass validates an attachment without reopening the database or caching
// a password. Copy the wrapped key first so Argon2 holds no database lock.
func (s *Store) CheckPass(pass []byte) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var h [88]byte
	if err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return ErrLocked
		}
		raw := b.Get([]byte("unlock"))
		if len(raw) != len(h) {
			return ErrLocked
		}
		copy(h[:], raw)
		return nil
	}); err != nil {
		return false
	}
	wrap := derive(pass, h[:16])
	defer clear(wrap)
	key, e := open(wrap, "unlock", h[16:])
	defer clear(key)
	return e == nil && subtle.ConstantTimeCompare(key, s.key) == 1
}
