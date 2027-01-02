package ui

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
)

// The name is shared with authenticated contacts only, never to discovery.
const nameFile = "companion.name"

func validName(s string) bool {
	return textsafe.Printable(s, 96) && utf8.RuneCountInString(s) <= 24 && ansi.StringWidth(s) > 0
}
func loadName(dir string) string {
	b := readLocal(dir, nameFile, 96)
	if !validName(string(b)) {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func readLocal(dir, file string, limit int64) []byte {
	path := filepath.Join(dir, file)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil
	}
	return b
}
func storeName(dir, name string) error { return storeLocal(dir, nameFile, name) }
func storeLocal(dir, file, name string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".companion-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(name)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, file))
}
func (l *launch) rename(name string) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		l.notice = "Use 1 to 24 printable characters."
		return
	}
	if l.background != nil {
		if l.background.SaveName(name) != nil {
			l.notice = "Could not save your encrypted name."
			return
		}
	} else if _, err := os.Lstat(filepath.Join(l.dir, "private.db")); !os.IsNotExist(err) {
		l.notice = "Unlock private chat before changing your name."
		return
	} else if storeName(l.dir, name) != nil {
		l.notice = "Could not save your local name."
		return
	}
	l.companion = name
	l.renaming = false
	l.notice = "Name saved. Visible in messages you send."
}
func (l *launch) nameKey(k tea.KeyPressMsg) {
	m := &l.editor
	switch k.Code {
	case tea.KeyEsc:
		l.renaming = false
		l.notice = ""
	case tea.KeyEnter:
		if m.overflow {
			l.notice = "Invalid name. Try again."
		} else {
			l.rename(string(m.input))
		}
	default:
		m.edit(k)
		return
	}
	m.clearDraft()
}

// A label is signed with the message as printable text, never parsed as identity.
// This also lets unmodified peers verify and display labeled posts.
func named(name, text string) string {
	if validName(name) {
		return name + ": " + text
	}
	return text
}
