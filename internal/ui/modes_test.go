package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestModePicker(t *testing.T) {
	for _, size := range [][2]int{{32, 10}, {80, 24}, {144, 40}} {
		for _, plain := range []bool{false, true} {
			l := &launch{width: size[0], height: size[1], plain: plain, companion: "Luna"}
			key := func(code rune) { l.Update(tea.KeyPressMsg{Code: code}) }
			for _, word := range []string{"Wi-Fi", "passphrase", "windows", "Wi-Fi"} {
				v := l.View()
				s := ansi.Strip(v.Content)
				if v.Cursor != nil || !strings.Contains(s, "Luna") || !strings.Contains(s, word) || !strings.Contains(s, "How would you like to chat?") {
					t.Fatal(size, word, s)
				}
				if plain && strings.Contains(v.Content, "\x1b") {
					t.Fatal("color")
				}
				lines := strings.Split(s, "\n")
				if len(lines) != size[1] {
					t.Fatal("height")
				}
				for _, line := range lines {
					if ansi.StringWidth(line) >= size[0] {
						t.Fatal("width", line)
					}
				}
				for _, item := range []string{"Private chat", "Group room", "Local test", "/wifi", "/room", "/local"} {
					if !strings.Contains(s, item) {
						t.Fatal(item)
					}
				}
				key(tea.KeyDown)
			}
			key(tea.KeyEsc)
			if l.View().Cursor == nil {
				t.Fatal("no prompt")
			}
			key(tea.KeyEnter)
			if !strings.Contains(l.View().Content, "Private chat") {
				t.Fatal("reopen")
			}
			l.Update(tea.KeyPressMsg{Text: "/na"})
			if !strings.Contains(l.View().Content, "/name") {
				t.Fatal("slash")
			}
		}
	}
}
func TestConfirmMode(t *testing.T) {
	for _, tc := range []struct {
		arrow  rune
		choice int
	}{{0, 1}, {tea.KeyDown, 4}, {tea.KeyUp, 2}} {
		l := &launch{}
		if tc.arrow != 0 {
			l.Update(tea.KeyPressMsg{Code: tc.arrow})
		}
		_, cmd := l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if tc.choice == 1 {
			if l.options == nil || cmd != nil {
				t.Fatal("must choose adapter")
			}
		} else if cmd == nil || l.choice != tc.choice {
			t.Fatal(tc)
		}
	}
}
