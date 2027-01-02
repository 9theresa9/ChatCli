package ui

import (
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestRelayCommands(t *testing.T) {
	n, err := chat.Open(chat.Config{Dir: t.TempDir(), Pass: []byte("test passphrase"), ContactsOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	u := &console{Client: n}
	if !strings.Contains(u.command("/relay id"), n.Self()) || !strings.Contains(help, "/relay") {
		t.Fatal("id or help missing")
	}
	m := &model{console: u, easy: &guidedUI{stage: chatting}, contactPage: contactList}
	if !m.inboxCommand("/relay id") || !strings.Contains(m.overlay, n.Self()) {
		t.Fatal("cannot provision from contacts")
	}
	if !m.inboxCommand("/relay via not-a-device") || !strings.Contains(m.overlay, "verified") {
		t.Fatal("missing contact guard")
	}
}
