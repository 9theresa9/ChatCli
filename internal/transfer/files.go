package transfer

import (
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const Limit = 8 << 20

func safeName(name string) bool {
	if !textsafe.Printable(name, 160) || name != strings.TrimSpace(name) || strings.HasSuffix(name, ".") || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:*?\"<>|") {
		return false
	}
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimSpace(base))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
		return false
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if v, ok := strings.CutPrefix(base, prefix); ok && v != "" && strings.Contains("0123456789¹²³", v) {
			return false
		}
	}
	return filepath.IsLocal(name)
}

// ReadSource snapshots bounded bytes before preview so confirmation cannot send a replaced file.
func ReadSource(path string) (string, []byte, error) {
	path = strings.TrimSpace(path)
	if len(path) >= 2 && (path[0] == '"' || path[0] == '\'') && path[len(path)-1] == path[0] {
		path = path[1 : len(path)-1]
	}
	bad := errors.New("Choose a local regular file (1 byte to 8 MiB). No links or device names.")
	name := filepath.Base(path)
	if !textsafe.Printable(path, 4096) || !safeName(name) || strings.HasPrefix(strings.ReplaceAll(path, "\\", "/"), "//") || strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":") {
		return "", nil, bad
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > Limit {
		return "", nil, bad
	}
	f, e := os.Open(path)
	if e != nil {
		return "", nil, bad
	}
	defer f.Close()
	now, e := f.Stat()
	if e != nil || !os.SameFile(info, now) {
		return "", nil, bad
	}
	data := make([]byte, int(info.Size()))
	if _, e = io.ReadFull(f, data); e != nil {
		return "", nil, bad
	}
	return name, data, nil
}

// A unique private directory keeps the sender's basename intact. Never
// overwrite an existing entry or follow a destination symlink.
func save(dir, name string, data []byte) (string, error) {
	if !safeName(name) {
		return "", errors.New("unsafe filename")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return "", e
	}
	defer root.Close()
	const inbox = "Exports"
	if e = root.Mkdir(inbox, 0700); e != nil && !os.IsExist(e) {
		return "", e
	}
	info, e := root.Lstat(inbox)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("invalid inbox")
	}
	child := filepath.Join(inbox, fmt.Sprintf("%x", randBytes()[:6]))
	if e = root.Mkdir(child, 0700); e != nil {
		return "", e
	}
	rel := filepath.Join(child, name)
	f, e := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if e != nil {
		root.Remove(child)
		return "", e
	}
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		root.Remove(rel)
		root.Remove(child)
		return "", e
	}
	return filepath.Join(dir, rel), nil
}
func randBytes() []byte { b := make([]byte, 16); rand.Read(b); return b }

func displayPath(path string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, path)
}
