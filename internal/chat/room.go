package chat

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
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
	Group, Author, Text string
	Version, Seq        uint64
	Color               int
	Signature           []byte
}
type postID struct {
	Author string
	Seq    uint64
} // scoped to one group

type Room struct {
	Files     *transfer.Hub
	mu        sync.Mutex
	store     *history.Store
	meta      roomMeta
	self      string
	key       crypto.PrivKey
	posts     []Post
	seen      map[postID]int
	seq       uint64
	adapter   network.Adapter
	transport *network.Transport
	radar     *network.Radar
	listener  net.Listener
	peers     map[string]net.Conn
	colors    map[string]int
	dialing   map[string]bool
	slots     chan struct{}
	done      chan struct{}
	wg        sync.WaitGroup
	permit    string
	until     time.Time
	problem   string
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
	if !validID(id) {
		return false
	}
	p, _ := peer.Decode(id)
	pub, _ := p.ExtractPublicKey()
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
	r := &Room{Files: transfer.New(dir), seen: make(map[postID]int), peers: make(map[string]net.Conn), colors: make(map[string]int), dialing: make(map[string]bool), slots: make(chan struct{}, 16), done: make(chan struct{})}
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
		r.store, buf, e = history.Unlock(path, pass, func(b []byte) error {
			var p Post
			if json.Unmarshal(b, &p) != nil {
				return denied
			}
			r.posts = append(r.posts, p)
			return nil
		})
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
	for i, p := range r.posts {
		k := postID{p.Author, p.Seq}
		if _, dup := r.seen[k]; dup || p.Group != l.Group || !l.allows(r.self, p.Version) || !p.valid() {
			return nil, history.ErrLocked
		}
		r.seen[k] = i
		if p.Author == r.self {
			r.seq = max(r.seq, p.Seq)
		}
	}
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
	ok = true
	return r, nil
}
func (r *Room) save(l roster) error {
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
	if r.meta.List.Group != "" || !textsafe.Printable(name, 64) {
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
	if l.Owner != r.self || id == r.self || !l.allows(id, l.Version) {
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
func (r *Room) record(p Post) error {
	l := r.meta.List
	if p.Group != l.Group || !l.allows(p.Author, p.Version) || !l.allows(r.self, p.Version) {
		return denied
	}
	k := postID{p.Author, p.Seq}
	if idx, ok := r.seen[k]; ok {
		if string(encoded(r.posts[idx])) != string(encoded(p)) {
			return denied
		}
		return nil
	}
	if !p.valid() {
		return denied
	}
	if e := r.store.Append(encoded(p)); e != nil {
		r.problem = "Save failed. Check disk space and the history limit."
		return e
	}
	r.seen[k] = len(r.posts)
	r.posts = append(r.posts, p)
	return nil
}
func (r *Room) Send(text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	p := Post{Group: l.Group, Version: l.Version, Author: r.self, Seq: r.seq + 1, Text: text, Color: r.meta.Color}
	var e error
	p.Signature, e = r.key.Sign(p.bytes())
	if e != nil {
		return e
	}
	if e = r.record(p); e == nil {
		r.seq = p.Seq
	}
	return e
}
