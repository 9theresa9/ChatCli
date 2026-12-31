package ui

import (
	"bytes"
	"github.com/9theresa9/ChatCli/internal/chat"
	"os"
	"path/filepath"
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
	if !strings.Contains(l.View().Content, "Luna") || l.look.Color != 8 {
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
	if e != nil || len(entries) != 2 || entries[0].Name() != "companion.avatar" || entries[1].Name() != "companion.name" {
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
func TestMessageName(t *testing.T) {
	if named("seele", "你好") != "seele: 你好" || named("", "old") != "old" || named("bad\x1b", "old") != "old" {
		t.Fatal("unsafe label")
	}
}

func TestSignedMessageName(t *testing.T) {
	d := t.TempDir()
	pass := []byte("unlock this test")
	r, e := chat.OpenRoom(d, pass, true, 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Create("Room"); e != nil {
		t.Fatal(e)
	}
	if e = r.Send("legacy"); e != nil {
		t.Fatal(e)
	}
	u := roomUI{room: r, page: talking, editor: model{console: &console{name: "seele", plain: true}}}
	u.enter("你好")
	u.editor.name = "月亮"
	u.enter("again")
	if e = r.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(d, "room.db"))
	if e != nil || bytes.Contains(raw, []byte("seele")) || bytes.Contains(raw, []byte("月亮")) {
		t.Fatal("plaintext")
	}
	r, e = chat.OpenRoom(d, pass, false, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	p := r.View(0).Posts
	if len(p) != 3 || p[0].Text != "legacy" || p[1].Text != "seele: 你好" || p[2].Text != "月亮: again" {
		t.Fatal("labeled history")
	}
}
