package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"strconv"
	"strings"
	"testing"
)

func TestWelcomeAndFooter(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {44, 16}, {32, 10}} {
		l := &launch{dir: t.TempDir()}
		l.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		v := l.View()
		if v.Cursor == nil || v.Cursor.Y != sz[1]-3 || !strings.Contains(v.Content, "Type / for commands") || !strings.Contains(v.Content, "ChatCli") {
			t.Fatalf("bad welcome at %v", sz)
		}
		for _, line := range strings.Split(v.Content, "\n") {
			if ansi.StringWidth(line) >= sz[0] {
				t.Fatalf("overflow: %q", line)
			}
		}
	}
}

func TestPickAvatar(t *testing.T) {
	l := &launch{dir: t.TempDir()}
	text := func(s string) { l.Update(tea.KeyPressMsg{Text: s}) }
	seen := map[int]bool{}
	shapes := map[string]bool{}
	for i := 1; i <= 10; i++ {
		if seen[inks[i-1]] || shapes[mini(true, i)] || ansi.Strip(mini(false, i)) != mini(true, i) {
			t.Fatal(i)
		}
		seen[inks[i-1]] = true
		shapes[mini(true, i)] = true
		text("c")
		text(strconv.Itoa(i))
		l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if l.look.Color != i || l.picking {
			t.Fatal(i)
		}
	}
	text("C")
	text("11")
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !l.picking || l.look.Color != 10 {
		t.Fatal("invalid avatar")
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	l.plain = true
	v := l.View().Content
	if l.picking || strings.Contains(v, "\x1b") || !strings.Contains(v, sprites[0].face) {
		t.Fatal("plain view")
	}
}
