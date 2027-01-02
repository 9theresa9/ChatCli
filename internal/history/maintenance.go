package history

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	bolt "go.etcd.io/bbolt"
)

// ReplaceMessage replaces an existing one-based payload without changing the
// author's sequence index. Callers must keep the original identity in the
// encrypted tombstone so a later sync cannot resurrect a deleted post.
func (t *Tx) ReplaceMessage(pos int, data []byte) error {
	if t.writes == nil || pos < 1 || len(data) == 0 || len(data) > 31960 || data[0] == 0 {
		return ErrLocked
	}
	name := msgKey(uint64(pos))
	old, err := open(t.s.key, name, t.bucket.Get([]byte(name)))
	clear(old)
	if err != nil {
		return err
	}
	return t.bucket.Put([]byte(name), seal(t.s.key, name, data))
}

// ChangePass rewraps the data key in a single transaction. Used by the offline
// maintenance command only, after unlocking the archive with the old passphrase.
func (s *Store) ChangePass(pass []byte) error {
	if len(pass) > 512 || !utf8.Valid(pass) || utf8.RuneCount(pass) < 8 {
		return ErrLocked
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return wrapKey(tx.Bucket([]byte(bucket)), pass, s.key)
	})
}

// Audit authenticates all stored ciphertext, including opaque catalog entries
// for contacts no longer in the profile. Room signature and radix checks also
// need the signed roster and are performed by chat.
func (s *Store) Audit() error {
	return s.db.View(func(tx *bolt.Tx) error {
		bad := false
		for range tx.Check() {
			bad = true // Always drain bbolt's checker before ending the transaction.
		}
		b := tx.Bucket([]byte(bucket))
		if bad || b == nil {
			return ErrLocked
		}
		t := &Tx{s: s, bucket: b}
		return b.ForEach(func(k, v []byte) error {
			name := string(k)
			if name == "unlock" {
				return nil // already authenticated on unlock
			}
			raw, err := open(s.key, name, v)
			if err != nil {
				return err
			}
			defer clear(raw)
			var ref Ref
			switch {
			case strings.HasPrefix(name, "msg/") && len(raw) > 0 && raw[0] == 0:
				if json.Unmarshal(raw[1:], &ref) != nil || ref.Length == 0 {
					return ErrLocked
				}
			case strings.HasPrefix(name, "aux/") && len(raw) > 0 && raw[0] == '{':
				// Both private message and file records contain a Ref.
				var entry struct{ Ref Ref }
				if json.Unmarshal(raw, &entry) != nil {
					return ErrLocked
				}
				ref = entry.Ref
			default:
				return nil
			}
			if ref.Length != 0 || ref.Path != "" {
				data, err := t.Read(ref)
				clear(data)
				return err
			}
			return nil
		})
	})
}
