package ui

import (
	"errors"
	"github.com/9theresa9/ChatCli/internal/chat"
	"strings"
	"testing"
)

func TestMenuLock(t *testing.T) {
	n, err := chat.Open(chat.Config{Simulation: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	l := &launch{background: n, owner: &Session{}}
	l.owner.set(n)
	l.route("/lock")
	select {
	case <-n.Done():
	default:
		t.Fatal("client still running")
	}
	if l.background != nil || l.owner.private != nil || l.owner.Unlocked() || l.notice != "Private history locked." {
		t.Fatalf("lock did not clear the session: %q", l.notice)
	}
}

func TestMenuLockStorageError(t *testing.T) {
	l := &launch{background: &chat.Client{}, owner: &Session{}}
	l.owner.set(l.background)
	l.finishLock(errors.New("close failed"))
	if l.background != nil || l.owner.private != nil || l.owner.Unlocked() || !strings.Contains(l.notice, "storage error") {
		t.Fatalf("missing cleanup or storage warning: %q", l.notice)
	}
}
