package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"strings"
	"testing"
)

func TestDashboardAndDraftPrivacy(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("private pass")
	r, err := chat.OpenRoom(dir, pass, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Create("secret group"); err != nil {
		t.Fatal(err)
	}
	s := &Session{rooms: map[int]*chat.Room{1: r}, roomAccess: map[int]bool{}}
	defer s.Close()
	u := &roomUI{room: r, page: talking, editor: model{console: &console{plain: true}}}
	u.refresh()
	u.Update(tea.PasteMsg{Content: "private draft"})
	u.Update(tea.KeyPressMsg{Code: tea.KeyF6})
	if len(u.editor.input) > 0 {
		t.Fatal("not parked")
	}
	l := &launch{dir: dir, owner: s, idle: &idleLock{}, width: 80, height: 20, plain: true}
	l.route("/lang zh")
	l.route("/inbox")
	got := l.View().Content
	if strings.Contains(got, "secret group") || !strings.Contains(got, "已锁定") {
		t.Fatal(got)
	}
	s.roomAccess[1] = true
	l.route("/drafts")
	got = l.View().Content
	if !strings.Contains(got, "secret group") || !strings.Contains(got, "草稿") || strings.Contains(got, "private draft") {
		t.Fatal(got)
	}
	l.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if l.slot != 1 || l.choice != 4 {
		t.Fatal("wrong destination")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = chat.OpenRoom(dir, pass, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	u = &roomUI{room: r, page: talking, editor: model{console: &console{plain: true}}}
	u.refresh()
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if string(u.editor.input) != "private draft" || r.Count() != 0 {
		t.Fatal("restored text submitted without display")
	}
	u.note = "Old notice"
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v, err := r.Draft(u.snapshot.Self, nil); err != nil || v != "" || r.Count() != 1 {
		t.Fatal("draft retained after send")
	}
}

type testDrafts map[string]string

func (d testDrafts) Draft(k string, v *string) (string, error) {
	if v != nil {
		d[k] = *v
	}
	return d[k], nil
}
func TestDraftChangesScope(t *testing.T) {
	d := testDrafts{"B": "reply"}
	m := model{console: &console{}}
	m.bindDraft(d, "A")
	m.insert("private")
	m.captureDraft()
	m.bindDraft(d, "B")
	if string(m.input) != "reply" || d["A"] != "private" {
		t.Fatal("cross-chat draft")
	}
	m.clearDraft()
	m.insert("/ai ask confidential")
	m.captureDraft()
	m.flushDraft()
	if d["B"] != "reply" {
		t.Fatal("saved a command")
	}
}

func TestEmptyDashboardAndWhitespaceDraft(t *testing.T) {
	l := &launch{dir: t.TempDir(), idle: &idleLock{}, background: &chat.Client{}}
	l.inbox(false)
	if len(l.destinations) != 1 || l.destinations[0].locked || l.destinations[0].Name != "Private chats" {
		t.Fatalf("%+v", l.destinations)
	}
	d := testDrafts{}
	m := model{console: &console{}}
	m.bindDraft(d, "A")
	m.insert("   ")
	m.captureDraft()
	m.draftKey(tea.KeyPressMsg{Code: tea.KeyF6})
	if m.draft.parked || m.draft.dirty || len(d) > 0 {
		t.Fatal("saved whitespace")
	}
}
