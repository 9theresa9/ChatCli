package ui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
	"time"
)

func TestReadOnlyVisibleMessages(t *testing.T) {
	open := func() *chat.Client {
		c, err := chat.Open(chat.Config{Dir: t.TempDir(), Pass: []byte("private test")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	a, b := open(), open()
	a.Trust(b.Self(), "Bob")
	b.Trust(a.Self(), "Alice")
	if a.Connect(b.Address()) != "Connecting..." {
		t.Fatal("connect")
	}
	wait := func(check func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
			if check() {
				return
			}
		}
		t.Fatal("timeout")
	}
	wait(func() bool { return a.Current() != nil && b.Current() != nil })
	if a.Send(strings.Repeat("a", 1000)) != "" || a.Send("visible") != "" {
		t.Fatal("send")
	}
	wait(func() bool { return len(b.Recent(10)) == 2 })
	m := &model{console: &console{Client: b, plain: true}, width: 80, height: 12, contactPage: contactThread}
	m.refreshInbox()
	m.overlay = "search"
	m.readVisible()
	m.overlay = ""
	m.Update(tea.BlurMsg{})
	m.readVisible()
	m.Update(tea.FocusMsg{})
	m.contactPage = contactList
	m.readVisible()
	if b.Chats()[0].Unread != 2 {
		t.Fatal("hidden read")
	}
	m.contactPage = contactThread
	if !strings.Contains(m.View().Content, "visible") {
		t.Fatal("missing row")
	}
	m.readVisible()
	c := b.Chats()[0]
	if c.Unread != 1 || c.FirstUnread != 1 || b.Recent(1)[0].State != "Read" {
		t.Fatal(c)
	}
	if !m.inboxCommand("/delete all") || len(b.Recent(5)) != 2 {
		t.Fatal("missing confirmation")
	}
	if !m.inboxCommand("/delete 2 confirm") || len(b.Recent(5)) != 1 || strings.Contains(m.View().Content, "visible") {
		t.Fatal("delete")
	}
}

func TestRoomActionsAndBackgroundLock(t *testing.T) {
	pass := []byte("private test")
	r, err := chat.OpenRoom(t.TempDir(), pass, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Create("Test") != nil || r.Send("before") != nil {
		t.Fatal("room")
	}
	s := &Session{}
	u := &roomUI{owner: s, room: r, started: true, page: talking, editor: model{console: &console{plain: true}, width: 80, height: 24}}
	u.refresh()
	for _, line := range []string{"/edit 1 after", "/star 1", "/react 1 +", "/background on"} {
		u.Update(tea.PasteMsg{Content: line})
		u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	rows := r.View(0).Posts
	if len(rows) != 1 || !rows[0].Starred || rows[0].Text != "after" || rows[0].Reactions != "+" {
		t.Fatal(rows)
	}
	u.editor.name = "Alice"
	literal := `[sender "Bob"] literal`
	if msg, ok := u.roomTools("/thread 1 " + literal); !ok || !strings.Contains(msg, "saved") {
		t.Fatal(msg)
	}
	posts := r.View(0).Posts
	if len(posts) != 2 || posts[1].Text != "Alice: "+literal || posts[1].Name != "Alice" {
		t.Fatal(posts)
	}
	if _, ok := u.roomTools("/edit 4 updated"); !ok || r.View(0).Posts[1].Text != "Alice: updated" {
		t.Fatal("lost sender")
	}
	q, err := chat.ParseSearch("from:Alice updated")
	if err != nil || r.Search(q, 1) != nil || len(q.Hits) != 1 {
		t.Fatal(q, err)
	}
	if u.close() != nil || s.rooms[1] != r || r.Resume([]byte("invalid pass")) || !r.Resume(pass) {
		t.Fatal("background lease")
	}
	if s.Close() != nil || r.Resume(pass) {
		t.Fatal("room stayed unlocked")
	}
}

func TestAssistantStaleResult(t *testing.T) {
	m := &model{console: &console{}}
	ctx, cancel := context.WithCancel(t.Context())
	m.aiJob, m.cancelAI = ctx, cancel
	m.stopAI()
	m.finishAI(aiResult{ctx, "scope", "stale"}, "scope")
	if m.overlay != "" || ctx.Err() == nil {
		t.Fatal("stale assistant output")
	}
}

func TestInlineMarkup(t *testing.T) {
	text := "**bold** `code` ~~old~~"
	if rich := renderCode(text, false); rich == text || ansi.Strip(rich) != text || renderCode(text, true) != text {
		t.Fatal("changed markup content")
	}
}
