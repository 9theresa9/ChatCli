package ui

import (
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestRoomToolsCommands(t *testing.T) {
	r, err := chat.OpenRoom(t.TempDir(), []byte("room passphrase"), true, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Create("test"); err != nil {
		t.Fatal(err)
	}
	u := &roomUI{room: r, page: talking, editor: model{console: &console{plain: true}}}
	u.refresh()
	for _, test := range []struct{ line, want string }{
		{"/notice welcome", "updated"}, {"/notice", "welcome"}, {"/pinmsg 1", "updated"}, {"/pinmsg", "welcome"},
		{"/poll colors | red | blue", "posted"}, {"/vote 3 2", "recorded"}, {"/results 3", "blue · 1"},
		{"/vote 3 9", "option number"}, {"/joins", "joined"}, {"/admin 2 on", "member"}, {"/alias 2 bob", "member"}, {"/all meeting", "sent"},
	} {
		if text, ok := u.roomTools(test.line); !ok || !strings.Contains(text, test.want) {
			t.Errorf("%s: %s", test.line, text)
		}
	}
	if _, ok := u.groupTools("/help"); ok {
		t.Fatal("captured another command")
	}
}
