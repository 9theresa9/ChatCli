package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/libp2p/go-libp2p/core/crypto"
)

func TestLegacyPrivateKeyMigration(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("old passphrase")
	next := []byte("new passphrase")
	path := filepath.Join(dir, "private.db")
	book, key, err := identity.Simulation()
	checkRoom(t, err)
	db, err := history.Create(path, pass, []byte(book.Self.String()))
	checkRoom(t, err)
	checkRoom(t, db.Close())
	old := filepath.Join(dir, "device.key")
	legacy, err := crypto.MarshalPrivateKey(key)
	checkRoom(t, err)
	checkRoom(t, os.WriteFile(old, legacy, 0600))
	if Maintain(dir, 0, next, nil) == nil {
		t.Fatal("accepted wrong passphrase")
	}
	if got, err := os.ReadFile(old); err != nil || !bytes.Equal(got, legacy) {
		t.Fatal("failed unlock destroyed identity")
	}
	checkRoom(t, Maintain(dir, 0, pass, next))
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("plaintext key survived migration")
	}
	disk, err := os.ReadFile(path)
	checkRoom(t, err)
	if bytes.Contains(disk, legacy) {
		t.Fatal("plaintext key in database")
	}
	if Maintain(dir, 0, pass, nil) == nil {
		t.Fatal("old passphrase still unlocks")
	}
	// Crash between committing metadata and removing the legacy file.
	checkRoom(t, os.WriteFile(old, legacy, 0600))
	checkRoom(t, Maintain(dir, 0, next, nil))
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("cleanup not completed")
	}
	n, err := Open(Config{Dir: dir, Pass: next})
	checkRoom(t, err)
	defer n.Close()
	if n.Self() != book.Self.String() {
		t.Fatal("identity changed")
	}
}

func TestRoomMaintenance(t *testing.T) {
	dir := t.TempDir()
	pass, next := []byte("before change"), []byte("after change")
	r, err := OpenRoomSlot(dir, 2, pass, true, 1)
	checkRoom(t, err)
	checkRoom(t, r.Create("sample"))
	checkRoom(t, r.Send("message"))
	checkRoom(t, r.Close())
	if Maintain(dir, 2, pass, []byte("short")) == nil {
		t.Fatal("accepted short password")
	}
	checkRoom(t, Maintain(dir, 2, pass, next))
	checkRoom(t, Maintain(dir, 2, next, nil))
	files, err := filepath.Glob(filepath.Join(dir, "rooms", "2", "data", "*", "Sent", "Chat", "*.enc"))
	if err != nil || len(files) != 1 {
		t.Fatal("missing fixture", err)
	}
	checkRoom(t, os.Remove(files[0]))
	if Maintain(dir, 2, next, nil) == nil {
		t.Fatal("missing shard undetected")
	}
}

func TestIdentityWarning(t *testing.T) {
	dir := t.TempDir()
	c := mailNode(t, dir, "self")
	if _, err := os.Stat(filepath.Join(dir, "device.key")); !os.IsNotExist(err) {
		t.Fatal("plaintext device key created")
	}
	alice, _, err := identity.Simulation()
	checkRoom(t, err)
	bob, _, err := identity.Simulation()
	checkRoom(t, err)
	c.Trust(alice.Self.String(), "Alice")
	c.Trust(bob.Self.String(), "Bob")
	if c.IdentityWarning(alice.Self.String(), "Alice") != "" {
		t.Fatal("same identity warned")
	}
	if !strings.Contains(c.IdentityWarning(bob.Self.String(), "alice"), "fingerprint") {
		t.Fatal("unexpected device with saved name was not flagged")
	}
}

func TestLegacyIdentityMismatch(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test passphrase")
	keyPath := filepath.Join(dir, "device.key")
	checkRoom(t, os.WriteFile(keyPath, []byte("bad"), 0600))
	if _, _, _, err := openPrivate(dir, pass); err == nil {
		t.Fatal("accepted malformed legacy key")
	}
	path := filepath.Join(dir, "private.db")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created archive from a bad key")
	}
	book, _, err := identity.Simulation()
	checkRoom(t, err)
	db, err := history.Create(path, pass, []byte(book.Self.String()))
	checkRoom(t, err)
	checkRoom(t, db.Close())
	_, key, err := identity.Simulation()
	checkRoom(t, err)
	other, err := crypto.MarshalPrivateKey(key)
	checkRoom(t, err)
	checkRoom(t, os.WriteFile(keyPath, other, 0600))
	if Maintain(dir, 0, pass, nil) == nil {
		t.Fatal("accepted conflicting identity")
	}
	if got, err := os.ReadFile(keyPath); err != nil || !bytes.Equal(got, other) {
		t.Fatal("removed conflicting key")
	}
	db, meta, err := history.Unlock(path, pass, nil)
	checkRoom(t, err)
	defer db.Close()
	if string(meta) != book.Self.String() {
		t.Fatal("overwrote archive metadata")
	}
}

func TestRoomMaintenanceDoesNotExpire(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test passphrase")
	r, err := unlockRoom(dir, pass, true, 1)
	checkRoom(t, err)
	checkRoom(t, r.Create("sample"))
	checkRoom(t, r.Send("message"))
	checkRoom(t, r.store.Update(func(tx *history.Tx) error { return tx.Put("expirations", []expiry{{Scope: "room", Number: 1, At: 1}}) }))
	checkRoom(t, r.Close())
	checkRoom(t, Maintain(dir, 1, pass, nil))
	r, err = unlockRoom(dir, pass, false, 0)
	checkRoom(t, err)
	defer r.Close()
	row, err := r.read(0)
	checkRoom(t, err)
	if row.Deleted || !strings.Contains(row.Text, "message") {
		t.Fatal("maintenance expired row")
	}
}

func TestProtectedBookMigration(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test passphrase")
	other, _, err := identity.Simulation()
	checkRoom(t, err)
	legacy := filepath.Join(dir, "profile.json")
	raw := []byte(`{"Color":8,"Friends":{"` + other.Self.String() + `":{"Alias":"sensitive-alias","Color":1}}}`)
	// Install a pre-upgrade private store and its original profile.
	_, key, err := identity.Simulation()
	checkRoom(t, err)
	meta, err := crypto.MarshalPrivateKey(key)
	checkRoom(t, err)
	path := filepath.Join(dir, "private.db")
	s, err := history.Create(path, pass, meta)
	checkRoom(t, err)
	checkRoom(t, s.Close())
	checkRoom(t, os.WriteFile(legacy, raw, 0600))
	checkRoom(t, os.WriteFile(filepath.Join(dir, "companion.name"), []byte("PrivateName"), 0600))
	if _, err := Open(Config{Dir: dir, Pass: []byte("wrong password")}); err == nil {
		t.Fatal("accepted invalid passphrase")
	}
	if data, _ := os.ReadFile(legacy); !bytes.Equal(data, raw) {
		t.Fatal("locked migration")
	}
	for range 2 {
		c, err := Open(Config{Dir: dir, Pass: pass})
		checkRoom(t, err)
		if c.DisplayName() != "PrivateName" || c.Snapshot().Friends[other.Self.String()].Alias != "sensitive-alias" {
			t.Fatal("lost contacts")
		}
		checkRoom(t, c.Shutdown())
		for _, file := range []string{legacy, path} {
			data, err := os.ReadFile(file)
			checkRoom(t, err)
			if bytes.Contains(data, []byte("sensitive-alias")) || bytes.Contains(data, []byte("PrivateName")) {
				t.Fatal("plaintext contact")
			}
		}
		// Simulate an interruption after committing the sealed snapshot.
		checkRoom(t, os.WriteFile(legacy, raw, 0600))
	}
	checkRoom(t, os.WriteFile(legacy, bytes.ReplaceAll(raw, []byte("sensitive-alias"), []byte("modified")), 0600))
	if _, err := Open(Config{Dir: dir, Pass: pass}); err == nil {
		t.Fatal("replaced encrypted contacts with legacy file")
	}
}
