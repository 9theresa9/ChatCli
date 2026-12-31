package ui

import (
	"os"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

func TestLocalName(t *testing.T) {
	dir := t.TempDir()
	l := &launch{dir: dir, width: 80, height: 24}
	send := func(s string) { l.Update(tea.PasteMsg{Content: s}); l.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) }
	send("/name Luna")
	if !strings.Contains(l.View().Content, "Luna") {
		t.Fatal("inline rename")
	}
	send("/avatar")
	l.Update(tea.KeyPressMsg{Text: "8"})
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(l.View().Content, "Luna") || l.avatar != 8 {
		t.Fatal("color changed name")
	}
	send("/name")
	send("月亮 Fox")
	if loadName(dir) != "月亮 Fox" {
		t.Fatal("interactive rename")
	}
	send("/name")
	l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	for _, s := range []string{strings.Repeat("a", 25), "a\x1bb", "x\u202ey", "\n", "\u0301"} {
		send("/name " + s)
		l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if loadName(dir) != "月亮 Fox" {
			t.Fatal("invalid rename")
		}
	}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != 1 || entries[0].Name() != "companion.name" {
		t.Fatal("unexpected files")
	}
}
func TestEnglishHome(t *testing.T) {
	l := &launch{width: 32, height: 10}
	for _, line := range []string{"", "/", "/help", "/avatar", "/name"} {
		l.Update(tea.KeyPressMsg{Text: line})
		if strings.ContainsFunc(l.View().Content, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Fatal(line)
		}
		l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	}
}
