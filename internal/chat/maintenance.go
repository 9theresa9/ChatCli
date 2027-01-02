package chat

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
)

// A display name is a claim. Never replace a pinned identity on the strength
// of a familiar name, even if the newcomer has a separate, valid pairing.
func (n *Client) IdentityWarning(id, name string) string {
	if n.vault == nil || name == "" {
		return ""
	}
	friends := n.Snapshot().Friends
	if _, trusted := friends[id]; !trusted {
		return ""
	}
	duplicate := false
	if err := n.vault.View(func(t *history.Tx) error {
		for other, friend := range friends {
			if other == id {
				continue
			}
			var log directLog
			if _, err := t.Get("log/"+other, &log); err != nil {
				return err
			}
			if strings.EqualFold(log.Name, name) || strings.EqualFold(friend.Alias, name) {
				duplicate = true
				break
			}
		}
		return nil
	}); err != nil {
		return "Cannot check contact names. Verify full fingerprints."
	}
	if duplicate {
		return "Identity warning: another device uses this name. Verify the full fingerprint for " + id
	}
	return ""
}

// Maintain unlocks exactly one existing archive without opening a listener.
// Slot zero selects private history. A nil replacement requests a full check.
func Maintain(dir string, slot int, pass, replacement []byte) (err error) {
	var s *history.Store
	var room *Room
	if slot == 0 {
		if _, err := os.Lstat(filepath.Join(dir, "private.db")); err != nil {
			return errors.New("Private archive not found")
		}

		s, _, _, err = openPrivate(dir, pass)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, s.Close()) }()
	} else {
		root, e := roomDirectory(dir, slot)
		if e != nil {
			return e
		}
		room, err = unlockRoom(root, pass, false, 0)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, room.Close()) }()
		s = room.store
	}
	if replacement != nil {
		return s.ChangePass(replacement)
	}
	if err := s.Audit(); err != nil {
		return err
	}
	if room != nil {
		for i := range room.Count() {
			if _, err := room.read(i); err != nil {
				return err
			}
		}
	}
	return nil
}
