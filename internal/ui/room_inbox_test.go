package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestRoomListRequiresCurrentTerminalUnlock(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("room password")
	open := func(n int, name, body string) *chat.Room {
		t.Helper()
		r, err := chat.OpenRoomSlot(dir, n, pass, true, 1)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		if r.Create(name) != nil || r.Send(body) != nil {
			t.Fatal("room setup")
		}
		return r
	}
	parked := open(2, "parked", "private text")
	active := open(1, "active", "recent post")
	if parked.Preference("pin", true) != nil {
		t.Fatal("pin failed")
	}
	var session Session
	defer session.Close()
	for i := range 2 {
		err := session.Attach(Options{Dir: dir, Bell: terminalBell}, func(m tea.Model) error {
			a := m.(*launcher)
			if i == 0 {
				u := &roomUI{owner: &session, room: parked, started: true, background: true, slot: 2}
				if err := u.close(); err != nil {
					return err
				}
				list := roomList(dir, &session, &roomUI{slot: 1, room: active})
				if !strings.Contains(list, "[2] parked · pinned") || !strings.Contains(list, "private text") || strings.Index(list, "private text") >= strings.Index(list, "recent post") {
					t.Fatal(list)
				}
			}
			a.route("/rooms")
			if i == 1 && (strings.Contains(a.notice, "parked") || strings.Contains(a.notice, "private text") || strings.Contains(a.notice, "pinned")) {
				t.Fatal("disclosed parked room in new terminal")
			}
			if strings.Contains(a.notice, "active") || strings.Contains(a.notice, "recent post") {
				t.Fatal("disclosed inactive room")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	u := &roomUI{room: active, page: talking, editor: model{console: &console{plain: true}, input: []rune("/unread"), pos: 7, width: 90, height: 24}}
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(u.note, "No unread") {
		t.Fatal("unread command missing", u.note)
	}
}
