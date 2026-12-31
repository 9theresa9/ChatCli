package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"strings"
	"testing"
)

func editing(t *testing.T) *model {
	n, e := chat.Open(chat.Config{Simulation: true})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(n.Close)
	return &model{console: &console{Client: n, plain: true}, width: 80, height: 24}
}
func TestMixedEditing(t *testing.T) {
	m := editing(t)
	m.Update(tea.KeyPressMsg{Text: "ab你"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m.Update(tea.KeyPressMsg{Text: "好"})
	if string(m.input) != "ab好你" {
		t.Fatal(string(m.input))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if string(m.input) != "ab" {
		t.Fatal(string(m.input))
	}
}
func TestCursorSurvivesIncoming(t *testing.T) {
	m := editing(t)
	m.Update(tea.KeyPressMsg{Text: "你好abc"})
	before := m.View()
	m.Update(chat.Event{Text: "new message"})
	after := m.View()
	if before.Cursor == nil || after.Cursor == nil || before.Cursor.Position != after.Cursor.Position || before.Cursor.Y != 23 || before.Cursor.X != 9 {
		t.Fatalf("bad cursor %v %v", before.Cursor, after.Cursor)
	}
	if string(m.input) != "你好abc" {
		t.Fatal("draft changed")
	}
	m.Update(tea.PasteMsg{Content: "asda阿松大\r\n朋友"})
	if string(m.input) != "你好abcasda阿松大 朋友" {
		t.Fatal(string(m.input))
	}
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if len(m.input) != 0 {
		t.Fatal("clear")
	}
	m.Update(tea.PasteMsg{Content: strings.Repeat("你好", 120)})
	m.Update(tea.WindowSizeMsg{Width: 36, Height: 12})
	v := m.View()
	if v.Cursor.Y != 11 || v.Cursor.X >= 36 || v.Cursor.X < 2 {
		t.Fatal(v.Cursor)
	}
}
func TestColorPolicy(t *testing.T) {
	for _, v := range []struct {
		tty, vt, noColor, plain bool
		mode                    string
		ok                      bool
	}{
		{true, true, false, false, "auto", true}, {true, false, false, false, "auto", false},
		{true, true, true, false, "auto", false}, {false, true, false, false, "auto", false},
		{true, true, false, true, "always", false}, {true, true, true, false, "always", true},
		{true, true, false, false, "never", false},
	} {
		if useColor(v.tty, v.vt, v.noColor, v.plain, v.mode) != v.ok {
			t.Fatal(v)
		}
	}
}
