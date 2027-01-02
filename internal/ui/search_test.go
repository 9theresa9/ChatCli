package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestRoomSearchUnlock(t *testing.T) {
	d := t.TempDir()
	open := func(slot int, pass, word string) *chat.Room {
		r, err := chat.OpenRoomSlot(d, slot, []byte(pass), true, 1)
		if err != nil {
			t.Fatal(err)
		}
		if r.Create("room") != nil || r.Send(word) != nil {
			t.Fatal("setup")
		}
		return r
	}
	first := open(1, "first password", "shared one")
	defer first.Close()
	second := open(2, "second password", "shared two")
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	u := roomUI{dir: d, slot: 1, room: first, page: talking, editor: model{console: &console{plain: true}, width: 96, height: 20}}
	u.refresh()
	line := func(s string) {
		if s != "" {
			u.Update(tea.PasteMsg{Content: s})
		}
		u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	line("/search shared")
	if !strings.Contains(u.editor.overlay, "shared one") || strings.Contains(u.editor.overlay, "shared two") {
		t.Fatal(u.editor.overlay)
	}
	line("/search shared scope:rooms")
	u.Update(tea.PasteMsg{Content: "/reply 1 hidden"})
	if u.page != searchUnlock || strings.Contains(u.View().Content, "hidden") {
		t.Fatal("leaked passphrase")
	}
	u.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if u.page != talking || u.searching != nil || first.Count() != 1 || len(u.editor.input) != 0 {
		t.Fatal("cancel")
	}
	line("/search shared scope:rooms")
	line("")
	if !strings.Contains(u.editor.overlay, "Skipped 1") || strings.Contains(u.editor.overlay, "shared two") {
		t.Fatal(u.editor.overlay)
	}
	line("/search shared scope:all")
	if u.note == "" || u.page != talking {
		t.Fatal("missing locked private notice")
	}
	c := pairedConsole(t)
	c.command("shared private")
	if got := c.command("/search shared from:me"); !strings.Contains(got, "shared private") {
		t.Fatal(got)
	}
	if got := c.command("/search missing"); !strings.Contains(got, "No matches") {
		t.Fatal(got)
	}
	u.private = c.Client
	line("/search shared scope:all")
	line("incorrect password")
	if u.page != searchUnlock || u.note == "" {
		t.Fatal("unlock error")
	}
	line("second password")
	for _, s := range []string{"room 1 #1", "room 2 #1", "shared one", "shared two", "shared private"} {
		if !strings.Contains(u.editor.overlay, s) {
			t.Fatal("missing cross-room hit", s, u.editor.overlay)
		}
	}
	if u.page != talking || u.room != first || first.Count() != 1 || u.searching != nil {
		t.Fatal("search changed active room")
	}
	r, err := chat.OpenRoomSlot(d, 2, []byte("second password"), false, 0)
	if err != nil {
		t.Fatal("slot still in use", err)
	}
	defer r.Close()
}

func TestSearchLockedAndSimulation(t *testing.T) {
	a := launch{}
	a.route("/search missing")
	if a.notice == "" || a.choice != 0 {
		t.Fatal("locked")
	}
	n, err := chat.Open(chat.Config{Simulation: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	c := &console{Client: n}
	for _, cmd := range []string{"/search word", "/reply 1 body"} {
		if got := c.command(cmd); got != chat.ErrHistoryLocked.Error() {
			t.Fatal(cmd, got)
		}
	}
}

func TestRoomSenderSearch(t *testing.T) {
	r, e := chat.OpenRoom(t.TempDir(), []byte("test password"), true, 1)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if r.Create("sample") != nil || r.Send("Bob: lunch") != nil {
		t.Fatal("setup")
	}
	u := roomUI{room: r, page: talking, editor: model{console: &console{name: "Team: Luna", plain: true}, width: 96, height: 20}}
	u.refresh()
	for _, line := range []string{"hello", "/reply 1 answer"} {
		u.Update(tea.PasteMsg{Content: line})
		u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	for filter, count := range map[string]int{"from:Bob": 0, "from:Team": 0, `from:"Team: Luna"`: 2, "from:me": 3} {
		q, e := chat.ParseSearch(filter)
		if e != nil {
			t.Fatal(e)
		}
		if e = r.Search(q, 1); e != nil || len(q.Hits) != count {
			t.Errorf("%s: %v %v", filter, q.Hits, e)
		}
	}
}

func TestRoomSearchNext(t *testing.T) {
	r, err := chat.OpenRoom(t.TempDir(), []byte("test password"), true, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Create("demo"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if err := r.Send("needle"); err != nil {
			t.Fatal(err)
		}
	}
	u := &roomUI{room: r, page: talking, editor: model{console: &console{plain: true}}}
	u.search("/search needle")
	if !strings.Contains(u.editor.overlay, "/search next") || strings.Count(u.editor.overlay, "needle") != 8 {
		t.Fatal(u.editor.overlay)
	}
	u.search("/search next")
	if strings.Count(u.editor.overlay, "needle") != 2 || u.editor.nextSearch != nil {
		t.Fatal(u.editor.overlay)
	}
	u.search("/search next")
	if !strings.Contains(u.note, "No next page") {
		t.Fatal(u.note)
	}
}
