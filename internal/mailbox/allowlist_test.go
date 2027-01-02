package mailbox

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestServiceAllowlist(t *testing.T) {
	var pairs [][2]string
	var ids []string
	for range MaxDevices {
		id := actor(t).Self
		for _, other := range ids {
			pairs = append(pairs, [2]string{id, other})
		}
		ids = append(ids, id)
	}
	extra := actor(t).Self
	for name, bad := range map[string][][2]string{
		"empty": nil, "same": {{ids[0], ids[0]}}, "malformed": {{strings.Repeat("x", 52), ids[0]}},
		"duplicate": {pairs[0], pairs[0]}, "reverse": {pairs[0], {ids[0], ids[1]}},
		"devices": append(pairs[len(pairs)-9:], [2]string{extra, ids[0]}),
		"pairs":   append(pairs, [2]string{extra, ids[0]}),
	} {
		if ValidatePairs(bad) == nil {
			t.Fatal(name)
		}
	}
	s, err := OpenService(filepath.Join(t.TempDir(), "queue"), pairs)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// All 90 directions polling for a full window must fit without evicting a nonce.
	if err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("requests"))
		expiry := binary.BigEndian.AppendUint64(nil, uint64(time.Now().Unix()+121))
		for _, id := range ids {
			for j := range 9 * 91 {
				if err := b.Put([]byte(fmt.Sprintf("%s%032x", id, j)), expiry); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.View(func(tx *bolt.Tx) error {
		if s.nonceFull(tx.Bucket([]byte("requests")), ids[0]) {
			return errFull
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestServiceRejectsUnsafeDatabase(t *testing.T) {
	dir := t.TempDir()
	pairs := [][2]string{{actor(t).Self, actor(t).Self}}
	reject := func(name string) {
		t.Helper()
		if s, err := OpenService(name, pairs); err == nil {
			s.Close()
			t.Fatal("accepted unsafe file")
		}
	}
	reject(dir)
	if runtime.GOOS == "windows" {
		return
	}
	file := filepath.Join(dir, "db")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	reject(link)
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	reject(file)
	if info, err := os.Stat(file); err != nil || info.Size() != 0 {
		t.Fatal("modified file")
	}
}
