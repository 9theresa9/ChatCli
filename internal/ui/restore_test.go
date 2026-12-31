package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"strings"
	"testing"
)

func TestRestore(t *testing.T) {
	d := t.TempDir()
	r, e := chat.OpenRoom(d, []byte("sample unlock"), true, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Create("demo"); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 120; i++ {
		if e = r.Send("hello"); e != nil {
			t.Fatal(e)
		}
	}
	u := roomUI{room: r, page: restore, selection: 1, editor: model{width: 32, height: 10, console: &console{plain: true}}}
	key := func(k rune) { u.Update(tea.KeyPressMsg{Code: k}) }
	line := func(s string) { u.Update(tea.PasteMsg{Content: s}); key(tea.KeyEnter) }
	if !strings.Contains(u.View().Content, "Last 50") {
		t.Fatal("selector")
	}
	key(tea.KeyDown)
	key(tea.KeyEnter)
	key(tea.KeyEsc)
	key(tea.KeyUp)
	key(tea.KeyEnter)
	if u.page != connection || len(u.snapshot.Posts) != 50 {
		t.Fatal("default")
	}
	u.Update(tea.KeyPressMsg{Text: "3"})
	key(tea.KeyEnter)
	for _, c := range []struct {
		line string
		n    int
	}{{"/tail -n 20", 20}, {"/history all", 100}, {"/history 0", 0}, {"new", 1}, {"/history 20", 20}, {"/history --all", 100}, {"/history -1", 100}, {"/tail -n 7; whoami", 100}, {"/send --help", 100}, {"/tail --help", 100}, {"/history --help", 100}} {
		line(c.line)
		if len(u.snapshot.Posts) != c.n {
			t.Fatal(c.line, len(u.snapshot.Posts))
		}
	}
	if r.View(0).Total != 121 {
		t.Fatal("command leaked")
	}
}
