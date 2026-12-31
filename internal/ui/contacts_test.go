package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
)

func TestContactPickerNarrowAndStale(t *testing.T) {
	c, err := chat.Open(chat.Config{ContactsOnly: true, Dir: t.TempDir(), Pass: []byte("synthetic pass")})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	m := model{console: &console{Client: c, plain: true}, width: 32, height: 10, easy: &guidedUI{stage: chatting}}
	m.showContacts()
	// Even if a row becomes stale, its label and screen position confer no trust.
	for i := 0; i < 10; i++ {
		m.list = append(m.list, chat.Conversation{Name: "同名联系人测试", ID: fmt.Sprintf("test%08d", i)})
	}
	key := func(code rune) { m.Update(tea.KeyPressMsg{Code: code}) }
	for i := 0; i < 10; i++ {
		body := m.View().Content
		if !strings.Contains(body, fmt.Sprintf("#%08d", i)) || strings.Contains(body, "\x1b") {
			t.Fatal(body)
		}
		for _, line := range strings.Split(body, "\n") {
			if ansi.StringWidth(line) > 31 {
				t.Fatal("overflow")
			}
		}
		key(tea.KeyDown)
	}
	if !strings.Contains(m.View().Content, "> Enable Wi-Fi") {
		t.Fatal("missing pair option")
	}
	key(tea.KeyUp)
	key(tea.KeyEnter)
	if m.contactPage != contactList || m.Focus() != "" || len(m.list) != 0 {
		t.Fatal("stale contact selected")
	}
	key(tea.KeyEsc)
	m.Update(tea.PasteMsg{Content: "draft"})
	key(tea.KeyEnter)
	if m.Focus() != "" || m.picker != nil || len(m.input) != 0 {
		t.Fatal("unaddressed paste acted as a selection")
	}
}
