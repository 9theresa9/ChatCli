package history

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	bolt "go.etcd.io/bbolt"
)

const backupFormat = "ChatCli/backup/1/"
const backupChunk = 64 << 10

// Only persistent ChatCli files belong in a backup. Never capture Exports,
// IPC endpoints, standalone secrets or arbitrary files alongside a database.
var archivePath = regexp.MustCompile(`^(profile\.json|companion\.(name|avatar)|private\.db|(rooms/([2-9]|[1-9][0-9])/)?(room\.db|data/[0-9]{6}/(Sent|Received)/(Chat|Files|Pictures)/[a-f0-9]{32}\.enc))$`)

var archiveSlot = regexp.MustCompile(`^rooms/([2-9]|[1-9][0-9])$`)

var errBackup = errors.New("Invalid or incomplete backup, or wrong backup passphrase")

// Backup holds shared locks on the source databases throughout the copy.
// A busy archive fails closed. Publication is atomic and never replaces a file.
func Backup(dir, dest string, pass []byte) error {
	if !utf8.Valid(pass) || utf8.RuneCount(pass) < 8 || len(pass) > 512 {
		return ErrLocked
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return errors.New("Backup requires a regular data directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat("device.key"); !os.IsNotExist(err) {
		return errors.New("Unlock private chat once to encrypt the old device key before backup")
	}
	var files []string
	locks := make(map[string]*bolt.DB)
	defer func() {
		for _, db := range locks {
			db.Close()
		}
	}()
	// WalkDir visits data/ before private.db and room.db. Lock each
	// archive root on entry, before enumerating any referenced shards.
	lock := func(name string) error {
		st, err := root.Lstat(filepath.FromSlash(name))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || !st.Mode().IsRegular() {
			return errBackup
		}
		db, file, err := openArchive(filepath.Join(dir, name), true)
		if err != nil {
			return errors.New("Cannot lock archive. Stop ChatCli and close standalone sessions.")
		}
		if !sameFile(file, st) {
			db.Close()
			return errBackup
		}
		locks[name] = db
		return nil
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch {
			case name == ".":
				if err := lock("private.db"); err != nil {
					return err
				}
				return lock("room.db")
			case archiveSlot.MatchString(name):
				return lock(path.Join(name, "room.db"))
			case name == "rooms", name == "data", strings.HasPrefix(name, "data/"), strings.HasPrefix(name, "rooms/"):
				return nil
			}
			return fs.SkipDir
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("Symlink in backup source")
		}
		if !archivePath.MatchString(name) {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errBackup
		}
		if strings.HasSuffix(name, ".db") && locks[name] == nil {
			return errBackup
		}
		files = append(files, name)
		return nil
	})
	if err != nil {
		return err
	}
	if len(locks) == 0 {
		return errors.New("No ChatCli archives found")
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".chatcli-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	salt := make([]byte, 16)
	rand.Read(salt)
	if _, err = f.Write(append([]byte(backupFormat), salt...)); err != nil {
		return err
	}
	key := derive(pass, salt)
	defer clear(key)
	var index uint64
	write := func(raw []byte) error {
		index++
		buf := seal(key, backupFormat+strconv.FormatUint(index, 10), raw)
		_, err := f.Write(buf)
		return err
	}
	buf := make([]byte, backupChunk)
	defer clear(buf)
	for _, name := range files {
		src, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		err = backupFile(src, name, buf, write)
		closeErr := src.Close()
		if err != nil || closeErr != nil {
			return errors.Join(err, closeErr)
		}
	}
	if err = write(make([]byte, headerSize)); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), dest)
}

// Encrypt the size and path as well as the payload. Fixed-size headers and
// monotonic authenticated frame numbers bind boundaries and the final marker.
const headerSize = 128

func backupFile(f *os.File, name string, buf []byte, write func([]byte) error) error {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || len(name) > headerSize-8 {
		return errBackup
	}
	header := make([]byte, headerSize)
	binary.BigEndian.PutUint64(header, uint64(st.Size()))
	copy(header[8:], name)
	if err = write(header); err != nil {
		return err
	}
	for remaining := st.Size(); remaining > 0; {
		part := buf[:min(int64(len(buf)), remaining)]
		if _, err := io.ReadFull(f, part); err != nil {
			return err
		}
		if err := write(part); err != nil {
			return err
		}
		remaining -= int64(len(part))
	}
	return nil
}

// Restore stages the entire authenticated stream in a private sibling folder.
// A missing final marker, bad path or duplicate entry discards the whole copy.
func Restore(dir, src string, pass []byte) error {
	dir = filepath.Clean(dir)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return errors.New("Restore requires a new data directory. Choose an unused -dir path.")
	}
	if st, err := os.Lstat(src); err != nil || !st.Mode().IsRegular() {
		return errBackup
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	header := make([]byte, len(backupFormat)+16)
	if _, err = io.ReadFull(f, header); err != nil || string(header[:len(backupFormat)]) != backupFormat {
		return errBackup
	}
	key := derive(pass, header[len(backupFormat):])
	defer clear(key)
	var index uint64
	buf := make([]byte, backupChunk+40)
	read := func(size int) ([]byte, error) {
		index++
		cipher := buf[:size+40]
		if _, err := io.ReadFull(f, cipher); err != nil {
			return nil, errBackup
		}
		raw, err := open(key, backupFormat+strconv.FormatUint(index, 10), cipher)
		if err != nil {
			return nil, errBackup
		}
		return raw, nil
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".chatcli-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	hasDB := false
	for {
		header, err := read(headerSize)
		if err != nil {
			return err
		}
		size := binary.BigEndian.Uint64(header)
		name := strings.TrimRight(string(header[8:]), "\x00")
		if name == "" {
			if n, err := f.Read(buf[:1]); n != 0 || err != io.EOF || size != 0 || !hasDB {
				return errBackup
			}
			return os.Rename(tmp, dir)
		}
		if !archivePath.MatchString(name) {
			return errBackup
		}
		hasDB = hasDB || strings.HasSuffix(name, ".db")
		if err := restoreFile(filepath.Join(tmp, filepath.FromSlash(name)), size, read); err != nil {
			return err
		}
	}
}

func restoreFile(path string, size uint64, read func(int) ([]byte, error)) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	for size > 0 {
		data, err := read(int(min(size, backupChunk)))
		if err != nil {
			return err
		}
		size -= uint64(len(data))
		_, err = f.Write(data)
		clear(data)
		if err != nil {
			return err
		}
	}
	return f.Sync()
}
