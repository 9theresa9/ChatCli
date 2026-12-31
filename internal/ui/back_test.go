package ui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

func TestEscapeLayers(t *testing.T) {
	a := &launcher{launch: &launch{dir: t.TempDir(), width: 32, height: 10, plain: true}}
	key := func(code rune) {
		t.Helper()
		if _, cmd := a.Update(tea.KeyPressMsg{Code: code}); cmd != nil {
			t.Fatal("left launcher")
		}
	}
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	if a.prompt {
		t.Fatal("expected mode picker")
	}
	a.Update(tea.PasteMsg{Content: "/chats"})
	key(tea.KeyEnter)
	for _, label := range []string{"Set private", "Repeat private"} {
		a.Update(tea.PasteMsg{Content: "/quit密钥测试"})
		s := a.View().Content
		if !strings.Contains(s, label) || !strings.Contains(s, "Esc") || strings.Contains(s, "quit") {
			t.Fatal("unmasked or missing prompt")
		}
		if label == "Set private" {
			key(tea.KeyEnter)
		}
	}
	key(tea.KeyEsc)
	if !strings.Contains(a.View().Content, "Set private") || strings.Contains(a.View().Content, "*") {
		t.Fatal("repeat did not reset")
	}
	key(tea.KeyEsc)
	if a.choice != 0 || !strings.Contains(a.View().Content, "Type /") {
		t.Fatal("not home")
	}
}
func TestRoomEscapeRepeat(t *testing.T) {
	u := &roomUI{fresh: true, editor: model{console: &console{plain: true}, width: 80, height: 24}}
	u.Update(tea.PasteMsg{Content: "synthetic password"})
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	b := u.confirmation
	u.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if u.page != unlock || u.back || len(u.confirmation) > 0 || len(b) == 0 || strings.Trim(string(b), "\x00") != "" {
		t.Fatal("confirmation not cleared")
	}
}

func TestMessagePalette(t *testing.T) {
	for i, ink := range inks {
		color := i + 1
		if (appearance{Color: color}).ink() != ink {
			t.Fatal("palette mismatch")
		}
		line := messageLine(false, color, 42, 0, "Luna: 中文", "Delivered")
		if !strings.Contains(line, paint(false, ink, faces[i]+" Luna: 中文")) || !strings.HasSuffix(line, paint(false, muted, "  Delivered")) {
			t.Fatal(color)
		}
		if strings.Contains(messageLine(true, color, 42, 0, "Luna: 中文", "Delivered"), "\x1b") {
			t.Fatal("plain mode")
		}
	}
	for i := range sprites {
		c := appearance{Shape: i}.tint()
		if c < 1 || c > 10 {
			t.Fatal("invalid default", i)
		}
	}
	if messageText(false, 0, "old") != "old" {
		t.Fatal("invented color")
	}
}
