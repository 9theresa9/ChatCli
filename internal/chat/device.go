package chat

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

// The private database owns both identity and history. Old archives stored the
// public ID in metadata and the signing key in a separate plaintext file.
func openPrivate(dir string, pass []byte) (*history.Store, *identity.Book, crypto.PrivKey, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, nil, err
	}
	keyPath := filepath.Join(dir, "device.key")
	legacy, err := legacyKey(keyPath)
	if err != nil {
		return nil, nil, nil, err
	}
	defer clear(legacy)
	path := filepath.Join(dir, "private.db")
	var s *history.Store
	var meta []byte
	if _, statErr := os.Lstat(path); os.IsNotExist(statErr) {
		meta = legacy
		if meta == nil {
			// A surviving friend list is evidence of a lost identity.
			if _, err := os.Lstat(filepath.Join(dir, "profile.json")); !os.IsNotExist(err) {
				return nil, nil, nil, errors.New("Missing private identity. Restore the complete data directory.")
			}
			k, _, e := crypto.GenerateEd25519Key(rand.Reader)
			if e != nil {
				return nil, nil, nil, e
			}
			meta, e = crypto.MarshalPrivateKey(k)
			if e != nil {
				return nil, nil, nil, e
			}
		}
		s, err = history.Create(path, pass, meta)
	} else {
		s, meta, err = history.Unlock(path, pass, nil)
	}
	defer clear(meta)
	if err != nil {
		return nil, nil, nil, err
	}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	raw := meta
	migrating := len(meta) == 52 && validID(string(meta))
	if migrating {
		raw = legacy
	}
	key, err := crypto.UnmarshalPrivateKey(raw)
	if err != nil || key.Type() != crypto.Ed25519 {
		return nil, nil, nil, history.ErrLocked
	}
	id, err := peer.IDFromPrivateKey(key)
	if err != nil || migrating && id.String() != string(meta) || legacy != nil && !bytes.Equal(legacy, raw) {
		return nil, nil, nil, errors.New("Private history belongs to another device")
	}
	book, err := identity.Open(dir, id)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := s.Index(nil); err != nil {
		return nil, nil, nil, err
	}
	if migrating {
		if err := s.SaveMeta(raw); err != nil {
			return nil, nil, nil, err
		}
	}
	// Commit the encrypted key first. A crash before unlink is recoverable:
	// the next unlock compares both copies before completing cleanup.
	if legacy != nil {
		if err := os.Remove(keyPath); err != nil {
			return nil, nil, nil, errors.New("Cannot remove old plaintext device key. Check directory permissions.")
		}
	}
	if err := book.Protect(s); err != nil {
		return nil, nil, nil, err
	}
	ok = true
	return s, book, key, nil
}

func legacyKey(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 256 {
		return nil, history.ErrLocked
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, history.ErrLocked
	}
	raw, err := io.ReadAll(io.LimitReader(f, 257))
	if err != nil || int64(len(raw)) != info.Size() {
		clear(raw)
		return nil, history.ErrLocked
	}
	key, err := crypto.UnmarshalPrivateKey(raw)
	if err != nil || key.Type() != crypto.Ed25519 {
		clear(raw)
		return nil, history.ErrLocked
	}
	return raw, nil
}

// Retire the old shared label only after it is recoverable from private.db.
// A conflicting file must never replace an authenticated display name.
func privateName(dir string, s *history.Store) (string, error) {
	var name string
	if err := s.View(func(tx *history.Tx) error { _, err := tx.Get("identity/name", &name); return err }); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "companion.name")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return name, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 96 {
		return "", errors.New("Invalid local name file. Check storage.")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	opened, statErr := f.Stat()
	raw, err := io.ReadAll(io.LimitReader(f, 97))
	closeErr := f.Close()
	if statErr != nil || !os.SameFile(info, opened) || err != nil || closeErr != nil || int64(len(raw)) != info.Size() || !validLabel(string(raw)) || name != "" && name != string(raw) {
		return "", errors.New("Conflicting display name. Check companion.name.")
	}
	name = string(raw)
	if err := s.Update(func(tx *history.Tx) error { return tx.Put("identity/name", name) }); err != nil {
		return "", err
	}
	if current, err := os.Lstat(path); err != nil || !os.SameFile(info, current) {
		return "", errors.New("Local display name changed during migration.")
	}
	if err := os.Remove(path); err != nil {
		return "", errors.New("Could not remove legacy display name.")
	}
	return name, nil
}

func (n *Client) DisplayName() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.name
}

func (n *Client) SaveName(name string) error {
	if !validLabel(name) || n.vault == nil {
		return ErrHistoryLocked
	}
	if err := n.vault.Update(func(tx *history.Tx) error { return tx.Put("identity/name", name) }); err != nil {
		return err
	}
	n.SetName(name)
	return nil
}
