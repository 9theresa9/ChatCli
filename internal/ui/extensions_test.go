package ui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/extension"
)

func TestCustomCommands(t *testing.T) {
	r := &extension.Registry{}
	c := extension.Command{Name: "/echo", Usage: "Show args", Run: func(ctx context.Context, args []string) (string, error) {
		if len(args) == 0 {
			panic("secret")
		}
		return strings.Join(args, " "), nil
	}}
	if err := r.Register(c); err != nil {
		t.Fatal(err)
	}
	u := &console{extensions: r, Client: &chat.Client{}}
	if u.command("/echo test line") != "test line" || u.command("/echo") != "Command failed." {
		t.Fatal("line mode")
	}
	room := &roomUI{page: talking, editor: model{console: u}}
	if !slices.Contains(room.actions(), actionItem{"/echo", "Show args"}) {
		t.Fatal("missing completion")
	}
	room.Update(tea.PasteMsg{Content: "/echo room"})
	room.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if room.editor.overlay != "room" {
		t.Fatal(room.editor.overlay)
	}
	for _, easy := range []*guidedUI{nil, {stage: chatting}} {
		m := &model{console: u, easy: easy}
		m.Update(tea.PasteMsg{Content: "/echo private"})
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.overlay != "private" {
			t.Fatal(m.overlay)
		}
	}
}

func TestReservedCommands(t *testing.T) {
	var r extension.Registry
	room := &roomUI{started: true}
	for _, items := range [][]actionItem{homeActions, advancedActions, room.actions()} {
		for _, item := range items {
			if r.Register(extension.Command{Name: item.name, Usage: "replace", Run: func(context.Context, []string) (string, error) { return "", nil }}) == nil {
				t.Fatal(item.name)
			}
		}
	}
}

func TestCustomCommandDoesNotCompleteBuiltinAlias(t *testing.T) {
	var r extension.Registry
	for _, name := range []string{"/exitnow", "/sen"} {
		if err := r.Register(extension.Command{Name: name, Usage: "Test", Run: func(context.Context, []string) (string, error) { return "", nil }}); err != nil {
			t.Fatal(err)
		}
	}
	m := &model{console: &console{extensions: &r}}
	for _, name := range []string{"/exit", "/sen", "/send"} {
		m.insert(name)
		got, ok := m.slash(tea.KeyPressMsg{Code: tea.KeyEnter}, m.actions())
		if !ok || got != name {
			t.Fatal(name, got)
		}
	}
}
