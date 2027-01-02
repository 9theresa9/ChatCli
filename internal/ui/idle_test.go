package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestAutoLockPolicy(t *testing.T) {
	p := &idleLock{}
	l := &launch{idle: p}
	c := &console{idle: p}
	if label, ok := c.custom("/autolock"); !ok || !strings.Contains(label, "off") {
		t.Fatal(label)
	}
	l.route("/autolock 3")
	if p.interval != 3*time.Minute {
		t.Fatal(l.notice)
	}
	for _, line := range []string{"/autolock -1", "/autolock 1441", "/autolock text", "/autolock 0 X"} {
		if label := c.command(line); p.interval != 3*time.Minute || !strings.Contains(label, "Use /autolock") {
			t.Fatal(line, label)
		}
	}
	p.last = time.Now().Add(-time.Minute)
	last := p.last
	for _, msg := range []tea.Msg{tea.WindowSizeMsg{}, refresh{}, roomTick{}, chat.Event{}} {
		if p.event(msg) || p.last != last {
			t.Fatal("non-input reset deadline")
		}
	}
	if p.event(tea.KeyPressMsg{}) || !p.last.After(last) {
		t.Fatal("missed keypress")
	}
	if p.expired(p.last.Add(p.interval-time.Nanosecond)) || !p.expired(p.last.Add(p.interval)) {
		t.Fatal("wrong boundary")
	}
	c.custom("/autolock 0")
	if p.expired(time.Now().Add(time.Hour)) || p.interval != 0 {
		t.Fatal("still armed")
	}
}

func TestIdleExpiryRedactsScreens(t *testing.T) {
	p := &idleLock{interval: time.Minute, last: time.Now().Add(-time.Hour)}
	a := &launcher{launch: &launch{idle: p, choice: 3, notice: "private"}}
	if a.Init() == nil {
		t.Fatal("missing alarm")
	}
	if _, cmd := a.Update(idleTick{}); cmd == nil || !a.expired || a.choice != 0 || strings.Contains(a.View().Content, "private") {
		t.Fatal("launcher still open")
	}
	p.last = time.Now().Add(-time.Hour)
	m := &model{console: &console{idle: p}, transcript: "private"}
	if _, cmd := m.Update(tea.KeyPressMsg{}); cmd == nil || !m.lock || strings.Contains(m.View().Content, "private") {
		t.Fatal("key revived expired chat")
	}
}

func TestIdleExpiryDetached(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("test passphrase")
	r, err := chat.OpenRoomSlot(dir, 1, pass, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s := &Session{rooms: map[int]*chat.Room{1: r}}
	defer s.Close()
	now := time.Now()
	s.idle = idleLock{interval: time.Minute, last: now}
	if err := s.LockIfIdle(now.Add(time.Minute)); err != nil || len(s.rooms) != 0 || r.Resume(pass) {
		t.Fatal("parked room still active without private", err)
	}
	n, err := chat.Open(chat.Config{Dir: dir, Pass: pass})
	if err != nil {
		t.Fatal(err)
	}
	s.set(n)
	s.idle.last = now
	if err := s.LockIfIdle(now); err != nil || !s.Unlocked() {
		t.Fatal("premature close", err)
	}
	if err := s.LockIfIdle(now.Add(time.Minute)); err != nil || s.Unlocked() {
		t.Fatal("private still active", err)
	}
	select {
	case <-n.Done():
	default:
		t.Fatal("client not stopped")
	}
}
