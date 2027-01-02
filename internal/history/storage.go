package history

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Usage counts logical bytes for known archive paths without opening any
// database or disclosing individual room names, filenames or message counts.
type Usage struct {
	Databases, Chat, Files, Pictures, Rollback int64
}

func StorageUsage(dir string) (Usage, error) {
	var usage Usage
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return usage, errors.New("Cannot inspect data directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return usage, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name == "." || name == "rooms" || archiveSlot.MatchString(name) ||
				path.Base(name) == "data" || strings.Contains("/"+name, "/data/") {
				return nil
			}
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		var category *int64
		switch {
		case strings.HasSuffix(name, ".db.precompact") && archivePath.MatchString(strings.TrimSuffix(name, ".precompact")):
			category = &usage.Rollback
		case !archivePath.MatchString(name):
			return nil
		case strings.HasSuffix(name, ".db"):
			category = &usage.Databases
		case strings.Contains(name, "/Chat/"):
			category = &usage.Chat
		case strings.Contains(name, "/Files/"):
			category = &usage.Files
		case strings.Contains(name, "/Pictures/"):
			category = &usage.Pictures
		default:
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		*category += info.Size()
		return nil
	})
	return usage, err
}

// Compact rewrites only the bbolt layout. Slot zero is the private archive.
// Both databases remain exclusively locked across the atomic replacement.
func Compact(dir string, slot int, pass []byte) (err error) {
	if runtime.GOOS != "linux" {
		return errors.New("Offline compaction requires a local Linux filesystem")
	}
	if st, e := os.Lstat(dir); e != nil || !st.IsDir() || slot < 0 || slot > 99 {
		return ErrLocked
	}
	name := "private.db"
	if slot != 0 {
		name = "room.db"
	}
	if slot > 1 {
		for _, part := range []string{"rooms", strconv.Itoa(slot)} {
			dir = filepath.Join(dir, part)
			if st, e := os.Lstat(dir); e != nil || !st.IsDir() {
				return ErrLocked
			}
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	parent, err := root.Open(".")
	if err != nil {
		return err
	}
	defer parent.Close()
	backup := name + ".precompact"
	if _, e := root.Lstat(backup); !os.IsNotExist(e) {
		return errors.New("Cannot create rollback copy. Check for an existing .precompact file")
	}
	source, meta, err := Unlock(filepath.Join(dir, name), pass, nil)
	clear(meta)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if err = source.Audit(); err != nil {
		return err
	}
	tmp := ".compact-" + rand.Text()
	var file *os.File
	dst, err := bolt.Open(filepath.Join(dir, tmp), 0600, &bolt.Options{
		Timeout: time.Second,
		OpenFile: func(_ string, flags int, mode os.FileMode) (*os.File, error) {
			var e error
			file, e = root.OpenFile(tmp, flags|os.O_CREATE|os.O_EXCL, mode)
			return file, e
		},
	})
	if file != nil {
		defer root.Remove(tmp)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dst.Close()) }()
	if err = bolt.Compact(dst, source.db, 16<<20); err != nil {
		return err
	}
	if err = dst.Sync(); err != nil {
		return err
	}
	if err = verifyCompact(source.db, dst); err != nil {
		return err
	}
	if err = rollbackCopy(root, source.file, backup); err != nil {
		return err
	}
	if err = parent.Sync(); err != nil {
		return err
	}
	current, err := root.Lstat(name)
	if err != nil || !sameFile(source.file, current) {
		return ErrLocked
	}
	replacement, err := root.Lstat(tmp)
	if err != nil || !sameFile(file, replacement) {
		return ErrLocked
	}
	if err = root.Rename(tmp, name); err != nil {
		return err
	}
	return parent.Sync()
}

// Compare keys and sealed values in lockstep, including metadata and counters.
// Reject unfamiliar schemas rather than silently discarding nested buckets.
func verifyCompact(src, dst *bolt.DB) error {
	return dst.View(func(out *bolt.Tx) error {
		bad := false
		for range out.Check() {
			bad = true
		}
		if bad {
			return ErrLocked
		}
		return src.View(func(in *bolt.Tx) error {
			for _, tx := range []*bolt.Tx{in, out} {
				c := tx.Cursor()
				k, _ := c.First()
				next, _ := c.Next()
				if string(k) != bucket || next != nil {
					return ErrLocked
				}
			}
			a, b := in.Bucket([]byte(bucket)), out.Bucket([]byte(bucket))
			if a.Sequence() != b.Sequence() {
				return ErrLocked
			}
			c := b.Cursor()
			k, v := c.First()
			err := a.ForEach(func(key, value []byte) error {
				if value == nil || !bytes.Equal(k, key) || !bytes.Equal(v, value) {
					return ErrLocked
				}
				k, v = c.Next()
				return nil
			})
			if err != nil || k != nil {
				return ErrLocked
			}
			return nil
		})
	})
}

// Publish a separate inode, never a hard link to a database a waiting legacy
// client could still write. A failed copy cannot leave a partial rollback file.
func rollbackCopy(root *os.Root, source *os.File, name string) error {
	info, err := source.Stat()
	if err != nil {
		return err
	}
	tmp := ".rollback-" + rand.Text()
	dst, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = io.CopyN(dst, io.NewSectionReader(source, 0, info.Size()), info.Size())
	if err == nil {
		err = dst.Sync()
	}
	if err = errors.Join(err, dst.Close()); err != nil {
		return err
	}
	return root.Link(tmp, name)
}
