package chat

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

const RoomLimit = 10

var denied = errors.New("Room permission denied or expired")

type member struct {
	Since uint64
	Color int
}
type roster struct {
	Group, Owner, Name string
	Version            uint64
	Members            map[string]member
	Signature          []byte
}
type roomMeta struct {
	Received map[string]int
	Key      []byte
	List     roster
	Color    int
}
type Post struct {
	Number, Read, Delivered, Recipients int   `json:"-"`
	At                                  int64 `json:"-"`
	Group, Author, Text                 string
	Version, Seq                        uint64
	Color                               int
	Signature                           []byte
}
type Room struct {
	extensions  *extension.Registry
	Files       *transfer.Hub
	mu          sync.Mutex
	store       *history.Store
	meta        roomMeta
	self        string
	key         crypto.PrivKey
	window      []Post
	windowStart int
	damaged     bool
	seq         uint64
	adapter     network.Adapter
	transport   *network.Transport
	radar       discovery
	listener    net.Listener
	peers       map[string]net.Conn
	colors      map[string]int
	dialing     map[string]bool
	slots       chan struct{}
	ctx         context.Context
	cancel      context.CancelFunc
	closeOnce   sync.Once
	closeErr    error
	wg          sync.WaitGroup
	permit      string
	until       time.Time
	problem     string
}

func encoded(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func validID(id string) bool {
	if len(id) != 52 {
		return false
	}
	p, e := peer.Decode(id)
	if e != nil || p.String() != id {
		return false
	}
	_, e = p.ExtractPublicKey()
	return e == nil
}
func verifyRoom(id string, data, sig []byte) bool {
	if len(id) != 52 {
		return false
	}
	p, err := peer.Decode(id)
	if err != nil || p.String() != id {
		return false
	}
	pub, err := p.ExtractPublicKey()
	if err != nil {
		return false
	}
	ok, e := pub.Verify(data, sig)
	return e == nil && ok
}
func (l roster) bytes() []byte {
	l.Signature = nil
	return append([]byte("ChatCli/roster/1\x00"), encoded(l)...)
}
func (p Post) bytes() []byte {
	p.Signature = nil
	return append([]byte("ChatCli/post/1\x00"), encoded(p)...)
}
func (l roster) valid() bool {
	_, e := hex.DecodeString(l.Group)
	if len(l.Group) != 32 || e != nil || !textsafe.Printable(l.Name, 64) || l.Version == 0 || len(l.Members) > RoomLimit || l.Members[l.Owner].Since != 1 {
		return false
	}
	for id, m := range l.Members {
		if !validID(id) || m.Since == 0 || m.Since > l.Version || m.Color < 1 || m.Color > 10 {
			return false
		}
	}
	return verifyRoom(l.Owner, l.bytes(), l.Signature)
}
func (l roster) allows(id string, v uint64) bool {
	m, ok := l.Members[id]
	return ok && v >= m.Since && v <= l.Version
}

func HasRoom(dir string) bool {
	_, e := os.Lstat(filepath.Join(dir, "room.db"))
	return !os.IsNotExist(e)
}

// An encrypted group identity never imports or replaces the legacy device.key.
func OpenRoom(dir string, pass []byte, create bool, color int) (*Room, error) {
	path := filepath.Join(dir, "room.db")
	r := &Room{peers: make(map[string]net.Conn), colors: make(map[string]int), dialing: make(map[string]bool), slots: make(chan struct{}, 16)}
	var e error
	if create {
		if e = os.MkdirAll(dir, 0700); e != nil {
			return nil, e
		}
		k, _, err := crypto.GenerateEd25519Key(rand.Reader)
		if err != nil {
			return nil, err
		}
		r.meta.Key, e = crypto.MarshalPrivateKey(k)
		if e != nil {
			return nil, e
		}
		r.meta.Color = 1
		if color >= 1 && color <= 10 {
			r.meta.Color = color
		}
		buf := encoded(r.meta)
		defer clear(buf)
		r.store, e = history.Create(path, pass, buf)
	} else {
		var buf []byte
		r.store, buf, e = history.Unlock(path, pass, nil)
		defer clear(buf)
		if e == nil && json.Unmarshal(buf, &r.meta) != nil {
			r.store.Close()
			return nil, history.ErrLocked
		}
	}
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			r.store.Close()
		}
	}()
	r.key, e = crypto.UnmarshalPrivateKey(r.meta.Key)
	if e != nil {
		return nil, history.ErrLocked
	}
	id, e := peer.IDFromPrivateKey(r.key)
	if e != nil {
		return nil, history.ErrLocked
	}
	r.self = id.String()
	l := r.meta.List
	if r.meta.Color < 1 || r.meta.Color > 10 || l.Group != "" && (!l.valid() || !l.allows(r.self, l.Version)) {
		return nil, history.ErrLocked
	}
	if e = r.store.Index(func(raw []byte) (history.Entry, error) {
		p, e := r.decode(raw)
		return history.Entry{Author: p.Author, Seq: p.Seq, Self: p.Author == r.self}, e
	}); e != nil {
		return nil, e
	}
	r.Files = transfer.Archived(dir, r.store, true)
	r.seq = r.store.LocalSeq()
	if color >= 1 && color <= 10 && color != r.meta.Color {
		r.meta.Color = color
		if e = r.save(l); e != nil {
			return nil, e
		}
	}
	r.transport, e = network.New(r.key)
	if e != nil {
		return nil, e
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	ok = true
	return r, nil
}
func (r *Room) save(l roster) error {
	if r.damaged {
		return history.ErrLocked
	}
	meta := r.meta
	meta.List = l
	meta.Received = maps.Clone(meta.Received)
	for id := range meta.Received {
		if l.Members[id].Since != r.meta.List.Members[id].Since {
			delete(meta.Received, id)
		}
	}
	b := encoded(meta)
	defer clear(b)
	if e := r.store.SaveMeta(b); e != nil {
		return e
	}
	r.meta = meta
	for id, c := range r.peers {
		if !l.allows(id, l.Version) {
			c.Close()
			delete(r.peers, id)
		}
	}
	return nil
}
func (r *Room) sign(l roster) error {
	l.Version++
	var e error
	l.Signature, e = r.key.Sign(l.bytes())
	if e != nil {
		return e
	}
	if !l.valid() {
		return denied
	}
	return r.save(l)
}
func (r *Room) Create(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.meta.List.Group != "" || !textsafe.Printable(name, 64) {
		return denied
	}
	var id [16]byte
	rand.Read(id[:])
	r.permit = ""
	return r.sign(roster{Group: hex.EncodeToString(id[:]), Owner: r.self, Name: name, Members: map[string]member{r.self: {1, r.meta.Color}}})
}
func (r *Room) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	if r.ctx.Err() != nil || l.Owner != r.self || id == r.self || !l.allows(id, l.Version) {
		return denied
	}
	l.Members = maps.Clone(l.Members)
	delete(l.Members, id)
	r.permit = ""
	return r.sign(l)
}
func (p Post) valid() bool {
	return p.Seq != 0 && p.Color >= 1 && p.Color <= 10 && textsafe.Printable(p.Text, network.MaxText) && verifyRoom(p.Author, p.bytes(), p.Signature)
}

// SetExtensions attaches the session observers before discovery starts.
func (r *Room) SetExtensions(registry *extension.Registry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.extensions = registry
}

func (r *Room) record(p Post) error {
	l := r.meta.List
	if p.Group != l.Group || !l.allows(p.Author, p.Version) || !l.allows(r.self, p.Version) {
		return denied
	}
	if r.damaged {
		return history.ErrLocked
	}
	if !p.valid() {
		return denied
	}
	idx, found, e := r.store.Lookup(p.Author, p.Seq)
	if e != nil {
		return r.corrupt()
	}
	if found {
		prior, e := r.read(idx)
		if e != nil {
			return r.corrupt()
		}
		if !bytes.Equal(encoded(prior), encoded(p)) {
			return denied
		}
		return nil
	}
	if e = r.store.AppendBatch([]history.Entry{{Author: p.Author, Seq: p.Seq, Self: p.Author == r.self, Data: encoded(p), OnAppend: func(tx *history.Tx) error { return r.track(tx, p) }}}); e != nil {
		if errors.Is(e, history.ErrLocked) {
			return r.corrupt()
		}
		r.problem = "Cannot save history. Check free disk space and permissions."
		return e
	}
	r.seq = r.store.LocalSeq()
	r.extensions.Publish(r.ctx, extension.Message{ID: l.Group, Room: true, Outgoing: p.Author == r.self, At: time.Now()})
	return nil
}
func (r *Room) corrupt() error {
	r.damaged = true
	r.problem = "Damaged history. Sync and writes stopped. Lock and check your backup."
	r.window = nil
	for _, c := range r.peers {
		c.Close()
	}
	return history.ErrLocked
}
func (r *Room) decode(raw []byte) (Post, error) {
	var p Post
	list := r.meta.List
	if json.Unmarshal(raw, &p) != nil || p.Group != list.Group || !list.allows(r.self, p.Version) || !p.valid() {
		return Post{}, history.ErrLocked
	}
	return p, nil
}
func (r *Room) read(i int) (Post, error) {
	var p Post
	e := r.store.Range(i, i+1, func(pos int, b []byte) error {
		var e error
		p, e = r.decode(b)
		if e != nil {
			return e
		}
		return r.store.Check(pos, p.Author, p.Seq)
	})
	return p, e
}
func (r *Room) Send(text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sendLocked(text)
}

func (r *Room) sendLocked(text string) error {
	l := r.meta.List
	if r.ctx.Err() != nil || !textsafe.Printable(text, network.MaxText-len(stampLayout)) {
		return denied
	}
	text = time.Now().UTC().Format(stampLayout) + text
	p := Post{Group: l.Group, Version: l.Version, Author: r.self, Seq: r.seq + 1, Text: text, Color: r.meta.Color}
	var e error
	p.Signature, e = r.key.Sign(p.bytes())
	if e != nil {
		return e
	}
	return r.record(p)
}
