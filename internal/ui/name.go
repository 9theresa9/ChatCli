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

// This display preference belongs to the launcher, never to a peer profile.
const nameFile = "companion.name"

func validName(s string) bool {
	return textsafe.Printable(s, 96) && utf8.RuneCountInString(s) <= 24 && ansi.StringWidth(s) > 0
}
func loadName(dir string) string {
	path := filepath.Join(dir, nameFile)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 96 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 97))
	if err != nil || !validName(string(b)) {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func storeName(dir, name string) error {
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
	return os.Rename(f.Name(), filepath.Join(dir, nameFile))
}
func (l *launch) rename(name string) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		l.notice = "Use 1 to 24 printable characters."
		return
	}
	if storeName(l.dir, name) != nil {
		l.notice = "Could not save your local name."
		return
	}
	l.companion = name
	l.renaming = false
	l.notice = "Name saved on this device."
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
