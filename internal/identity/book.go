package identity

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"maps"
	"os"
	"path/filepath"
	"sync"
)

type Contact struct {
	Alias string
	Color int
}
type Profile struct {
	Color   int
	Friends map[string]Contact
}
type Book struct {
	mu      sync.RWMutex
	path    string
	Self    peer.ID
	profile Profile
}

// Open loads public preferences for an identity already unlocked by the caller.
// Private keys never enter the profile or an unencrypted device file.
func Open(dir string, id peer.ID) (*Book, error) {
	if id.Validate() != nil {
		return nil, errors.New("invalid identity")
	}
	b := &Book{path: filepath.Join(dir, "profile.json"), Self: id, profile: Profile{Color: 1, Friends: map[string]Contact{}}}
	st, err := os.Lstat(b.path)
	if err == nil && (!st.Mode().IsRegular() || st.Size() > 65536) {
		return nil, errors.New("invalid profile")
	}
	raw, err := os.ReadFile(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &b.profile) != nil || b.profile.Color < 1 || b.profile.Color > 10 || b.profile.Friends == nil || len(b.profile.Friends) > 10 {
		return nil, errors.New("bad profile")
	}
	for k, v := range b.profile.Friends {
		p, e := peer.Decode(k)
		if e != nil || p.String() != k || p == id || !textsafe.Printable(v.Alias, 24) || v.Color < 1 || v.Color > 10 {
			return nil, errors.New("bad friend")
		}
	}
	return b, nil
}

func (b *Book) Snapshot() Profile {
	b.mu.RLock()
	defer b.mu.RUnlock()
	p := Profile{b.profile.Color, map[string]Contact{}}
	for k, v := range b.profile.Friends {
		p.Friends[k] = v
	}
	return p
}

// Publish a new snapshot only after persistence succeeds.
func (b *Book) Save(p Profile) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	p.Friends = maps.Clone(p.Friends)
	if b.path != "" && !b.write(p) {
		return false
	}
	b.profile = p
	return true
}

func (b *Book) write(p Profile) bool {
	raw, err := json.Marshal(p)
	if err != nil {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(b.path), "profile-")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if f.Close() != nil || err != nil || os.Rename(f.Name(), b.path) != nil {
		return false
	}
	return true
}

// Simulation identities and contacts live only for this run.
func Simulation() (*Book, crypto.PrivKey, error) {
	k, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	id, err := peer.IDFromPrivateKey(k)
	if err != nil {
		return nil, nil, err
	}
	return &Book{Self: id, profile: Profile{Color: 1 + int(id[len(id)-1])%10, Friends: map[string]Contact{}}}, k, nil
}
