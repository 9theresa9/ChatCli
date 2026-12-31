package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

type contact struct {
	Alias string
	Color int
}
type profile struct {
	Color   int
	Friends map[string]contact
}
type book struct {
	sync.RWMutex
	path string
	self peer.ID
	profile
}

func printable(s string, limit int) bool {
	if len(s) == 0 || len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func openBook(dir string) (*book, crypto.PrivKey, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	keypath := filepath.Join(dir, "device.key")
	data, err := os.ReadFile(keypath)
	if errors.Is(err, os.ErrNotExist) {
		key, _, e := crypto.GenerateEd25519Key(rand.Reader)
		if e != nil {
			return nil, nil, e
		}
		data, e = crypto.MarshalPrivateKey(key)
		if e != nil {
			return nil, nil, e
		}
		f, e := os.OpenFile(keypath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, nil, e
		}
		_, e = f.Write(data)
		ce := f.Close()
		if e != nil {
			return nil, nil, e
		}
		if ce != nil {
			return nil, nil, ce
		}
	} else if err != nil {
		return nil, nil, err
	}
	key, err := crypto.UnmarshalPrivateKey(data)
	if err != nil {
		return nil, nil, err
	}
	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	b := &book{path: filepath.Join(dir, "profile.json"), self: id, profile: profile{Color: 1, Friends: map[string]contact{}}}
	raw, err := os.ReadFile(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return b, key, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if json.Unmarshal(raw, &b.profile) != nil || b.Color < 1 || b.Color > 10 || b.Friends == nil || len(b.Friends) > 10 {
		return nil, nil, errors.New("bad profile")
	}
	for k, v := range b.Friends {
		p, e := peer.Decode(k)
		if e != nil || p.String() != k || p == id || !printable(v.Alias, 24) || v.Color < 1 || v.Color > 10 {
			return nil, nil, errors.New("bad friend")
		}
	}
	return b, key, nil
}
func (b *book) snapshot() profile {
	b.RLock()
	defer b.RUnlock()
	p := profile{b.Color, map[string]contact{}}
	for k, v := range b.Friends {
		p.Friends[k] = v
	}
	return p
}

// Only the command loop writes the contact book.
func (b *book) save(p profile) bool {
	if b.path == "" {
		b.Lock()
		b.profile = p
		b.Unlock()
		return true
	}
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
	b.Lock()
	b.profile = p
	b.Unlock()
	return true
}

// Simulation identities and contacts live only for this run.
func simulationBook() (*book, crypto.PrivKey, error) {
	k, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	id, err := peer.IDFromPrivateKey(k)
	if err != nil {
		return nil, nil, err
	}
	return &book{self: id, profile: profile{Color: 1 + int(id[len(id)-1])%10, Friends: map[string]contact{}}}, k, nil
}
