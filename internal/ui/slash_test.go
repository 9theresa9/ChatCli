package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestSlashHome(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {32, 10}, {24, 8}} {
		l := &launch{width: size[0], height: size[1]}
		l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		v := l.View()
		if strings.Contains(v.Content, "Local test") || !strings.Contains(v.Content, "Type / for commands") || v.Cursor.Y != l.height-3 {
			t.Fatal("home")
		}
		l.Update(tea.KeyPressMsg{Text: "/"})
		if !strings.Contains(l.View().Content, "/wifi") {
			t.Fatal("open")
		}
		l.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		l.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		v = l.View()
		if !strings.Contains(v.Content, "/room") || strings.Contains(v.Content, "/wifi") {
			t.Fatal("filter")
		}
		for _, row := range strings.Split(v.Content, "\n") {
			if ansi.StringWidth(row) >= l.width {
				t.Fatal("overflow")
			}
		}
		l.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if strings.Contains(l.View().Content, "/room") {
			t.Fatal("dismiss")
		}
		l.Update(tea.PasteMsg{Content: "/loc"})
		l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if l.choice != 2 {
			t.Fatal("route")
		}
	}
}
func TestSlashRoom(t *testing.T) {
	r, err := chat.OpenRoom(t.TempDir(), []byte("temporary test"), true, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.Create("测试"); err != nil {
		t.Fatal(err)
	}
	u := &roomUI{room: r, page: talking, editor: model{console: &console{plain: true}, width: 80, height: 24}}
	u.refresh()
	send := func(text string) {
		u.Update(tea.PasteMsg{Content: text})
		u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	send("  /unknown")
	send("/help")
	if r.View(0).Total != 0 {
		t.Fatal("command leaked")
	}
	send("//hello")
	s := r.View(0)
	if s.Total != 1 || s.Posts[0].Text != "/hello" {
		t.Fatal("escape")
	}
	send("/members")
	if u.page != members {
		t.Fatal("members")
	}
}
func TestPasswordIgnoresSlash(t *testing.T) {
	u := &roomUI{fresh: true, editor: model{console: &console{plain: true}, width: 80, height: 24}}
	u.Update(tea.PasteMsg{Content: "/room/something"})
	if strings.Contains(u.View().Content, "/room") {
		t.Fatal("password leaked")
	}
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if u.page != repeatPass {
		t.Fatal("wrong route")
	}
}
func TestHomeRoutes(t *testing.T) {
	for name, choice := range map[string]int{"/local": 2, "/advanced": 3, "/room": 4, "2": 2, "3": 3, "4": 4} {
		l := &launch{}
		l.Update(tea.KeyPressMsg{Text: name})
		_, cmd := l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if l.choice != choice || cmd == nil {
			t.Fatal(name)
		}
	}
	l := &launch{}
	l.Update(tea.KeyPressMsg{Text: "/"})
	l.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	l.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if string(l.editor.input) != "/quit" {
		t.Fatal("wrap")
	}
	_, cmd := l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || l.choice != 0 {
		t.Fatal("quit")
	}
}
