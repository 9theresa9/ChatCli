package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/chat"
)

func TestPlanTime(t *testing.T) {
	now := time.Date(2027, 1, 2, 23, 45, 0, 0, time.FixedZone("local", 8*3600))
	for _, s := range []string{"00:15", "30m", "2027-01-02T16:15:00Z"} {
		at, e := planTime(s, now)
		if e != nil || !at.Equal(now.Add(30*time.Minute)) {
			t.Fatal(s, at, e)
		}
	}
	if _, e := planTime("tomorrow", now); e == nil {
		t.Fatal("invalid time accepted")
	}
}

func TestMessageManagementUI(t *testing.T) {
	r, e := chat.OpenRoom(t.TempDir(), []byte("test passphrase"), true, 1)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Create("room"); e != nil {
		t.Fatal(e)
	}
	for _, text := range []string{"one", "two", "three"} {
		if e = r.Send(text); e != nil {
			t.Fatal(e)
		}
	}
	u := &roomUI{room: r, editor: model{console: &console{}}}
	u.refresh()
	command := func(line string) string {
		s, handled := u.roomTools(line)
		if !handled {
			t.Fatal("missing command", line)
		}
		return s
	}
	if _, ok := u.roomTools("/other"); ok {
		t.Fatal("overrode command")
	}
	if s := command("/jump 2"); !strings.Contains(s, "two") {
		t.Fatal(s)
	}
	if s := command("/jump 99"); strings.Contains(s, "three") {
		t.Fatal("out of range jump")
	}
	for _, line := range []string{"/schedule 2h secret", "/remind 2 10m", "/forward 1 id"} {
		if !strings.Contains(command(line), "private chats only") {
			t.Fatal("unsupported mode")
		}
	}
	if !strings.Contains(command("/clear"), "/delete all confirm") || len(r.View(0).Posts) != 3 {
		t.Fatal("clear must only show options")
	}
	command("/select 1-2")
	command("/select cancel")
	command("/select delete confirm")
	if len(r.View(0).Posts) != 3 {
		t.Fatal("cancel failed")
	}
	if s := command("/select 1-2"); !strings.Contains(s, "1, 2") {
		t.Fatal(s)
	}
	command("/select delete confirm")
	if rows := r.View(0).Posts; len(rows) != 1 || rows[0].Text != "three" {
		t.Fatal("wrong deletion", rows)
	}
}
