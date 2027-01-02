package ui

import (
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestMailboxCommands(t *testing.T) {
	n, err := chat.Open(chat.Config{Dir: t.TempDir(), Pass: []byte("test passphrase"), ContactsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	u := &console{Client: n}
	if !strings.Contains(u.command("/mailbox id"), n.Self()) || !strings.Contains(help, "sha256/") {
		t.Fatal("id or help missing")
	}
	m := &model{console: u, easy: &guidedUI{stage: chatting}, contactPage: contactList}
	if !m.inboxCommand("/mailbox id") || !strings.Contains(m.overlay, n.Self()) {
		t.Fatal("cannot provision from contacts")
	}
	if !m.inboxCommand("/mailbox on https://mail.example") || !strings.Contains(m.overlay, "verified") {
		t.Fatal("missing contact guard")
	}
}
