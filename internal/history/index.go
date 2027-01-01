package history

import (
	"encoding/binary"
	"encoding/json"
	"maps"
	"math"
	"strconv"

	bolt "go.etcd.io/bbolt"
)

// Entry is already authenticated by chat. The index and payload are committed
// together. Positions on disk start at 1; zero is an absent child.
type Entry struct {
	OnAppend func(*Tx) error
	Author   string
	Seq      uint64
	Self     bool
	Data     []byte
}
type directory struct {
	Format              int
	Count, Local, Nodes uint64
	Roots               map[string]uint64
}
type block [256 * 8]byte
type pages map[uint64]*block

func (s *Store) Count() int       { s.mu.RLock(); defer s.mu.RUnlock(); return int(s.count) }
func (s *Store) LocalSeq() uint64 { s.mu.RLock(); defer s.mu.RUnlock(); return s.dir.Local }
func msgKey(i uint64) string      { return "msg/" + strconv.FormatUint(i, 10) }
func nodeKey(n uint64) string     { return "index/" + strconv.FormatUint(n, 10) }

// An encrypted radix tree per author maps each byte of a sequence number
// to a child. Only an authenticated zero can mean "not seen". Losing a
// referenced node must never be interpreted as a new message.
func (s *Store) walk(b *bolt.Bucket, d *directory, author string, seq, insert uint64, dirty pages) (uint64, error) {
	if b == nil || author == "" || seq == 0 {
		return 0, ErrLocked
	}
	n := d.Roots[author]
	if n == 0 {
		if insert == 0 {
			return 0, nil
		}
		d.Nodes++
		n = d.Nodes
		d.Roots[author] = n
		dirty[n] = new(block)
	}
	var parent []byte
	for shift := 56; shift >= 0; shift -= 8 {
		if n > d.Nodes {
			return 0, ErrLocked
		}
		p := dirty[n]
		if p == nil {
			p = s.cache[n]
			if p == nil {
				name := nodeKey(n)
				buf, e := open(s.key, name, b.Get([]byte(name)))
				if e != nil || len(buf) != len(block{}) {
					return 0, ErrLocked
				}
				p = (*block)(buf)
				if s.cache == nil || len(s.cache) >= 64 {
					s.cache = make(pages)
				}
				s.cache[n] = p
			}
			if insert != 0 {
				// Assign a new authenticated address on each committed change.
				// Replaying an older encrypted leaf under its new key fails.
				if e := b.Delete([]byte(nodeKey(n))); e != nil {
					return 0, e
				}
				d.Nodes++
				n = d.Nodes
				if parent == nil {
					d.Roots[author] = n
				} else {
					binary.BigEndian.PutUint64(parent, n)
				}
				clone := *p
				p = &clone
				dirty[n] = p
			}
		}
		slot := p[int(byte(seq>>shift))*8:]
		next := binary.BigEndian.Uint64(slot)
		if shift == 0 {
			if next > d.Count {
				return 0, ErrLocked
			}
			if insert != 0 {
				if next != 0 {
					return 0, ErrLocked
				}
				binary.BigEndian.PutUint64(slot, insert)
				d.Count = insert
				if d.Count > math.MaxInt {
					return 0, ErrLocked
				}
			}
			return next, nil
		}
		if next == 0 {
			if insert == 0 {
				return 0, nil
			}
			d.Nodes++
			next = d.Nodes
			dirty[next] = new(block)
			binary.BigEndian.PutUint64(slot, next)
		}
		parent = slot
		n = next
	}
	return 0, ErrLocked
}
func (s *Store) Lookup(author string, seq uint64) (pos int, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.View(func(tx *bolt.Tx) error {
		n, e := s.walk(tx.Bucket([]byte(bucket)), &s.dir, author, seq, 0, nil)
		if n != 0 {
			pos = int(n - 1)
			found = true
		}
		return e
	})
	return
}
func (s *Store) Check(pos int, author string, seq uint64) error {
	i, ok, e := s.Lookup(author, seq)
	if e != nil || !ok || i != pos {
		return ErrLocked
	}
	return nil
}

// Index upgrades v1 in a single transaction after verification. Existing
// ciphertext remains untouched. A failed upgrade leaves the old file usable.
func (s *Store) Index(decode func([]byte) (Entry, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir.Format == 2 {
		return nil
	}
	return s.commit(nil, decode, true)
}
func (s *Store) AppendBatch(entries []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir.Format != 2 || len(entries) == 0 || len(entries) > 1024 {
		return ErrLocked
	}
	return s.commit(entries, nil, false)
}
func (s *Store) commit(entries []Entry, decode func([]byte) (Entry, error), upgrade bool) error {
	d := s.dir
	d.Roots = maps.Clone(d.Roots)
	if upgrade {
		d = directory{Format: 2, Roots: make(map[string]uint64)}
	}
	dirty := make(pages)
	e := s.Update(func(tx *Tx) error {
		b := tx.bucket
		if b == nil {
			return ErrLocked
		}
		n := len(entries)
		if upgrade {
			n = int(s.count)
			if b.Stats().KeyN != n+3 || n > 0 && decode == nil {
				return ErrLocked
			}
		}
		for i := 0; i < n; i++ {
			pos := d.Count + 1
			name := msgKey(pos)
			var item Entry
			if upgrade {
				data, e := open(s.key, name, b.Get([]byte(name)))
				if e != nil {
					return e
				}
				item, e = decode(data)
				clear(data)
				if e != nil {
					return ErrLocked
				}
			} else {
				item = entries[i]
				if len(item.Data) == 0 || b.Get([]byte(name)) != nil {
					return ErrLocked
				}
				ref, e := tx.Archive(item.Self, "Chat", item.Data)
				if e != nil {
					return e
				}
				if item.OnAppend != nil {
					if e := item.OnAppend(tx); e != nil {
						return e
					}
				}
				ptr, e := json.Marshal(ref)
				if e != nil {
					return e
				}
				if e := b.Put([]byte(name), seal(s.key, name, append([]byte{0}, ptr...))); e != nil {
					return e
				}
			}
			if _, e := s.walk(b, &d, item.Author, item.Seq, pos, dirty); e != nil {
				return e
			}
			if item.Self {
				d.Local = max(d.Local, item.Seq)
			}
		}
		for id, p := range dirty {
			key := nodeKey(id)
			if e := b.Put([]byte(key), seal(s.key, key, p[:])); e != nil {
				return e
			}
		}
		raw, e := json.Marshal(d)
		if e != nil {
			return e
		}
		defer clear(raw)
		return b.Put([]byte("count"), seal(s.key, "count", raw))
	})
	if e != nil {
		return e
	}
	s.dir = d
	s.count = d.Count
	s.cache = nil
	return nil
}

// Range reads a bounded zero-based half-open window. End the read transaction
// before the caller checks the auxiliary index or opens another transaction.
func (s *Store) Range(first, end int, visit func(int, []byte) error) error {
	if first < 0 || first > end || end > s.Count() || end-first > 256 {
		return ErrLocked
	}
	data := make([][]byte, end-first)
	defer func() {
		for _, v := range data {
			clear(v)
		}
	}()
	e := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return ErrLocked
		}
		for i := range data {
			name := msgKey(uint64(first + i + 1))
			raw := b.Get([]byte(name))
			if len(raw) > 32000 {
				return ErrLocked
			}
			v, e := open(s.key, name, raw)
			if e != nil {
				return e
			}
			if len(v) > 0 && v[0] == 0 {
				var ref Ref
				if json.Unmarshal(v[1:], &ref) != nil || ref.Length > 32000 {
					return ErrLocked
				}
				clear(v)
				v, e = (&Tx{s: s}).Read(ref)
				if e != nil {
					return e
				}
			}
			data[i] = v
		}
		return nil
	})
	if e != nil {
		return e
	}
	for i, b := range data {
		if e = visit(first+i, b); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) loadDirectory(raw []byte) error {
	if e := json.Unmarshal(raw, &s.dir); e != nil || s.dir.Format != 2 || s.dir.Roots == nil || s.dir.Count > math.MaxInt || s.dir.Nodes > math.MaxInt {
		return ErrLocked
	}
	if s.dir.Local > 0 && s.dir.Count == 0 || s.dir.Count > 0 && len(s.dir.Roots) == 0 {
		return ErrLocked
	}
	for _, id := range s.dir.Roots {
		if id == 0 || id > s.dir.Nodes {
			return ErrLocked
		}
	}
	s.count = s.dir.Count
	return nil
}
