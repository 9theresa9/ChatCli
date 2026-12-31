package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAvatarPreview(t *testing.T) {
	dir := t.TempDir()
	l := &launch{dir: dir, companion: "Luna", width: 32, height: 10}
	key := func(k rune) { l.Update(tea.KeyPressMsg{Code: k}) }
	check := func(word string) {
		v := l.View().Content
		if !strings.Contains(ansi.Strip(v), word) {
			t.Fatalf("missing %s: %s", word, v)
		}
		lines := strings.Split(v, "\n")
		if len(lines) != 10 {
			t.Fatal("height")
		}
		for _, s := range lines {
			if ansi.StringWidth(s) >= 32 {
				t.Fatal(s)
			}
		}
	}
	l.route("/avatar")
	for _, label := range []string{"Cat", "Robot", "Penguin", "Rabbit", "Fox", "Frog", "Yuki", "Kuro", "Momo", "Classic", "Cat"} {
		check(label)
		key(tea.KeyDown)
	}
	key(tea.KeyRight)
	key(tea.KeyEsc)
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("cancel wrote settings")
	}
	l.route("/avatar")
	key(tea.KeyDown)
	key(tea.KeyRight)
	key(tea.KeyEnter)
	check("Luna")
	if l.look != loadLook(dir) || l.look.Shape != 1 || l.look.Color != 7 {
		t.Fatal(l.look)
	}
	l.route("/avatar")
	key(tea.KeyDown)
	check("Penguin")
	key(tea.KeyEsc)
	if l.look != loadLook(dir) || l.look.Shape != 1 {
		t.Fatal("cancel")
	}
}
func TestLegacyTint(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "profile.json"), []byte(`{"Color":8}`), 0600)
	if loadLook(dir).Color != 8 {
		t.Fatal("lost existing color")
	}
	os.WriteFile(filepath.Join(dir, "companion.avatar"), []byte("99 99"), 0600)
	if loadLook(dir).Color != 8 {
		t.Fatal("invalid settings")
	}
}
func TestLargePortraits(t *testing.T) {
	for _, i := range []int{6, 7, 8} {
		l := launch{width: 80, height: 24, picking: true, preview: appearance{Shape: i}}
		v := l.View().Content
		if strings.Count(v, "▀") < 240 {
			t.Fatal("missing detailed portrait", i)
		}
		l.preview.Color = 9
		if l.View().Content == v {
			t.Fatal("no accent change")
		}
	}
}

func TestDetailedPortraitOnHome(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {122, 30}} {
		for i, s := range sprites {
			pixels := portraits[s.name]
			if pixels == nil {
				continue
			}
			for _, color := range []int{0, 9} {
				a := appearance{Shape: i, Color: color}
				l := launch{width: size[0], height: size[1], look: a, preview: a, companion: "seele"}
				for _, state := range []string{"preview", "saved", "menu"} {
					l.picking = state == "preview"
					l.prompt = state == "saved"
					l.notice = ""
					if l.prompt {
						l.notice = "Avatar selected. Saved locally."
					}
					v := l.View()
					body := strings.ReplaceAll(v.Content, "\x1b[48;5;16;38;5;231m", "")
					for y, line := range a.blocks(pixels, 30) {
						if !strings.Contains(body, line) {
							t.Errorf("%s %v %s tint=%d missing row %d", s.name, size, state, color, y)
							break
						}
					}
					if l.prompt && (v.Cursor == nil || v.Cursor.Y != l.height-3) {
						t.Fatal("prompt moved")
					}
					if state == "menu" && !strings.Contains(body, "/local") {
						t.Fatal("menu lost")
					}
				}
			}
		}
	}
}
