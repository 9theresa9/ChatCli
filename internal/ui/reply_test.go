package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestReplyCommands(t *testing.T) {
	r, err := chat.OpenRoom(t.TempDir(), []byte("test password"), true, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Create("test") != nil || r.Send("original") != nil {
		t.Fatal("setup")
	}
	u := roomUI{room: r, page: talking, editor: model{console: &console{plain: true}, width: 100, height: 24}}
	u.refresh()
	send := func(line string) {
		u.Update(tea.PasteMsg{Content: line})
		u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	for _, line := range []string{"/reply", "/reply 1", "/reply -1 no", "/reply 0 no", "/reply x no", "/reply 2 no", "/reply 999999999999999999999 no"} {
		send(line)
		if u.note == "" || r.Count() != 1 {
			t.Fatal("invalid reply", line)
		}
	}
	send("/reply 1 answer")
	view := u.View().Content
	if !strings.Contains(view, "[reply #1 ") || !strings.Contains(view, "\"original\"] answer") || !strings.Contains(view, "#2 ") {
		t.Fatal(view)
	}
}

func pairedConsole(t *testing.T) *console {
	t.Helper()
	open := func() *chat.Client {
		c, err := chat.Open(chat.Config{Dir: t.TempDir(), Pass: []byte("test password")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	a, b := open(), open()
	a.Trust(b.Self(), "B")
	b.Trust(a.Self(), "A")
	if a.Connect(b.Address()) != "Connecting..." {
		t.Fatal("dial")
	}
	select {
	case event := <-a.Events():
		if event.Kind != chat.Connected {
			t.Fatal(event)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("pairing timeout")
	}
	return &console{Client: a, plain: true}
}

func TestReplyLineAndAdvanced(t *testing.T) {
	c := pairedConsole(t)
	c.command("original")
	if got := c.command("/reply 1 line"); !strings.Contains(got, "\"original\"] line") {
		t.Fatal(got)
	}
	m := model{console: c, width: 100, height: 24}
	m.Update(tea.PasteMsg{Content: "/reply 1 advanced"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, view := range []string{m.View().Content, c.command("/history")} {
		if !strings.Contains(view, "#3 ") || !strings.Contains(view, "\"original\"] advanced") {
			t.Fatal(view)
		}
	}
}
