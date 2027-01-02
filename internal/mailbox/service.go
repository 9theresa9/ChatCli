package mailbox

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Service must be mounted behind TLS. No registration or public directory.
// Each server has a finite administrator-provisioned allowlist of device pairs.
type Service struct {
	db            *bolt.DB
	pairs         map[[2]string]bool
	slots         chan struct{}
	done, stopped chan struct{}
	closeOnce     sync.Once
	closeErr      error
}

const MaxDevices = 10
const MaxPairs = MaxDevices * (MaxDevices - 1) / 2

// ValidatePairs accepts one entry per unordered pair of ChatCli devices.
func ValidatePairs(pairs [][2]string) error {
	if len(pairs) < 1 || len(pairs) > MaxPairs {
		return ErrInvalid
	}
	ids := make(map[string]bool)
	seen := make(map[[2]string]bool)
	for _, p := range pairs {
		if p[0] == p[1] || seen[p] {
			return ErrInvalid
		}
		for _, id := range p {
			if !ids[id] {
				if _, err := deviceKey(id); err != nil {
					return err
				}
				ids[id] = true
				if len(ids) > MaxDevices {
					return ErrInvalid
				}
			}
		}
		seen[p] = true
		seen[[2]string{p[1], p[0]}] = true
	}
	return nil
}

// Keep the database inside the selected directory. Never initialize a
// different file if the existing entry changes between inspection and open.
func openDatabase(path string, flags int, mode os.FileMode) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(path)
	prior, err := root.Lstat(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		flags |= os.O_EXCL
	case err != nil:
		return nil, err
	case !prior.Mode().IsRegular():
		return nil, errors.New("mailbox database must be a regular file")
	default:
		flags &^= os.O_CREATE
	}
	f, err := root.OpenFile(name, flags, mode)
	if err != nil {
		return nil, err
	}
	current, err := f.Stat()
	if err != nil || !current.Mode().IsRegular() || prior != nil && !os.SameFile(prior, current) || runtime.GOOS != "windows" && current.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, errors.New("unsafe mailbox database or permissions")
	}
	return f, nil
}

func OpenService(path string, pairs [][2]string) (*Service, error) {
	if err := ValidatePairs(pairs); err != nil {
		return nil, err
	}
	s := &Service{pairs: make(map[[2]string]bool), slots: make(chan struct{}, 4), done: make(chan struct{}), stopped: make(chan struct{})}
	for _, p := range pairs {
		s.pairs[p] = true
		s.pairs[[2]string{p[1], p[0]}] = true
	}
	db, e := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second, OpenFile: openDatabase})
	if e != nil {
		return nil, e
	}
	s.db = db
	e = db.Update(func(t *bolt.Tx) error {
		for _, name := range []string{"headers", "bodies", "requests"} {
			if _, e := t.CreateBucketIfNotExists([]byte(name)); e != nil {
				return e
			}
		}
		return sweep(t, time.Now().Unix())
	})
	if e != nil {
		db.Close()
		return nil, e
	}
	go s.cleanup()
	return s, nil
}
func (s *Service) Close() error {
	s.closeOnce.Do(func() {
		close(s.done)
		<-s.stopped
		s.closeErr = s.db.Close()
	})
	return s.closeErr
}
func (s *Service) cleanup() {
	defer close(s.stopped)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case t := <-tick.C:
			_ = s.db.Update(func(tx *bolt.Tx) error { return sweep(tx, t.Unix()) })
		}
	}
}

type record struct {
	Seq  uint64
	Item Item
	Size int
}

func sweep(t *bolt.Tx, now int64) error {
	for _, name := range []string{"requests", "headers"} {
		b := t.Bucket([]byte(name))
		var expired [][]byte
		if e := b.ForEach(func(k, v []byte) error {
			var expiry int64
			if name == "requests" {
				if len(v) != 8 {
					return ErrInvalid
				}
				expiry = int64(binary.BigEndian.Uint64(v))
			} else {
				var r record
				if json.Unmarshal(v, &r) != nil {
					return ErrInvalid
				}
				expiry = r.Item.Expiry
			}
			if expiry <= now {
				expired = append(expired, bytes.Clone(k))
			}
			return nil
		}); e != nil {
			return e
		}
		for _, k := range expired {
			if e := b.Delete(k); e != nil {
				return e
			}
			if name == "headers" {
				if e := t.Bucket([]byte("bodies")).Delete(k); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

const nonceLimit = 4096

// Actor IDs have a fixed length. Keep the replay window intact across
// restarts and all pairings. Each direction polls every 2s, so up to
// 91 requests survive the 121s window plus one sweep interval. Leave
// room for transfers while retaining the original hard cap per signer.
func (s *Service) nonceFull(req *bolt.Bucket, actor string) bool {
	total := req.Stats().KeyN
	if total >= max(nonceLimit, len(s.pairs)*192) {
		return true
	}
	if total < nonceLimit/2 {
		return false
	}
	prefix := []byte(actor)
	cur := req.Cursor()
	count := 0
	for k, _ := cur.Seek(prefix); bytes.HasPrefix(k, prefix); k, _ = cur.Next() {
		count++
		if count >= nonceLimit/2 {
			return true
		}
	}
	return false
}

func (s *Service) ServeHTTP(w http.ResponseWriter, h *http.Request) {
	if h.Method != "POST" || h.URL.Path != "/v1" || h.TLS == nil {
		w.WriteHeader(403)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, h.Body, maxWire))
	var q request
	now := time.Now().Unix()
	if e != nil || json.Unmarshal(b, &q) != nil || !s.pairs[[2]string{q.Actor, q.Other}] || len(q.Nonce) != 32 || q.At < now-60 || q.At > now+60 || !verify(q.Actor, q.signed(), q.Signature) {
		w.WriteHeader(403)
		return
	}
	if q.Op != "list" {
		if _, e := hex.DecodeString(q.Item.ID); e != nil || len(q.Item.ID) != 64 {
			w.WriteHeader(400)
			return
		}
	}
	if q.Op == "put" && (!q.Item.valid(q.Actor, q.Other, now) || !validBody(q.Item)) {
		w.WriteHeader(403)
		return
	}
	var items []Item
	e = s.db.Update(func(t *bolt.Tx) error {
		req := t.Bucket([]byte("requests"))
		nonce := []byte(q.Actor + q.Nonce)
		if req.Get(nonce) != nil {
			return ErrInvalid
		}
		if s.nonceFull(req, q.Actor) {
			return errFull
		}
		if e := req.Put(nonce, binary.BigEndian.AppendUint64(nil, uint64(now+121))); e != nil {
			return e
		}
		var e error
		items, e = execute(t, q, now)
		return e
	})
	if e != nil {
		switch e {
		case errFull:
			w.WriteHeader(429)
		case ErrInvalid:
			w.WriteHeader(403)
		default:
			w.WriteHeader(503)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		Nonce string
		Items []Item
	}{q.Nonce, items})
}

var errFull = errors.New("mailbox quota exceeded")

func execute(t *bolt.Tx, q request, now int64) ([]Item, error) {
	from, to := q.Other, q.Actor
	if q.Op == "put" || q.Op == "withdraw" {
		from, to = to, from
	}
	prefix := []byte(from + to)
	key := []byte(from + to + q.Item.ID)
	h, b := t.Bucket([]byte("headers")), t.Bucket([]byte("bodies"))
	switch q.Op {
	case "drop", "withdraw":
		if e := h.Delete(key); e != nil {
			return nil, e
		}
		return nil, b.Delete(key)
	case "get":
		var r record
		if json.Unmarshal(h.Get(key), &r) != nil || r.Item.Expiry <= now {
			return nil, ErrInvalid
		}
		r.Item.Blob = bytes.Clone(b.Get(key))
		return []Item{r.Item}, nil
	case "list", "put":
	default:
		return nil, ErrInvalid
	}
	c := h.Cursor()
	var rows []record
	size := 0
	for k, v := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = c.Next() {
		var r record
		if json.Unmarshal(v, &r) != nil {
			return nil, ErrInvalid
		}
		if r.Item.Expiry <= now {
			continue
		}
		if q.Op == "put" && bytes.Equal(k, key) {
			return []Item{r.Item}, nil
		}
		rows = append(rows, r)
		size += r.Size
	}
	if q.Op == "list" {
		sort.Slice(rows, func(i, j int) bool { return rows[i].Seq < rows[j].Seq })
		items := make([]Item, 0, len(rows))
		for _, r := range rows {
			items = append(items, r.Item)
		}
		return items, nil
	}
	n := len(q.Item.Header) + len(q.Item.Blob)
	if len(rows) >= 128 || size+n > 32<<20 {
		return nil, errFull
	}
	seq, e := h.NextSequence()
	if e != nil {
		return nil, e
	}
	if e = b.Put(key, q.Item.Blob); e != nil {
		return nil, e
	}
	q.Item.Blob = nil
	data, e := json.Marshal(record{seq, q.Item, n})
	if e != nil {
		return nil, e
	}
	return []Item{q.Item}, h.Put(key, data)
}
