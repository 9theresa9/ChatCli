package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/chat"
)

type messageManager struct {
	selection, forward *chat.Selection
}
type managedChat interface {
	SelectMessages(int, int, string) (*chat.Selection, error)
	DeleteSelection(*chat.Selection) error
	LastRead() (int, error)
	Entries(int) ([]chat.Entry, error)
}

const privateHelp = actionHelp + "\n" + planHelp + "\n" + forwardHelp + "\n/filelimit 8|32|64 · /folder ABS_PATH"
const selectHelp = "/select 10-20 [on:YYYY-MM-DD] | /select on:YYYY-MM-DD (recent 100) | /select delete confirm | /select cancel"
const forwardHelp = "/forward N FULL_PEER_ID to preview, then repeat with confirm."
const planHelp = "/schedule 30m|HH:MM|RFC3339 text · /remind N 30m · either command: list | cancel ID"

func (m *messageManager) command(c managedChat, line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", false
	}
	switch f[0] {
	case "/select":
		return m.selectMessages(c, f), true
	case "/jump", "/lastread":
		var num int
		var err error
		n, private := c.(*chat.Client)
		var peer string
		if private {
			peer = n.Focus()
		}
		if f[0] == "/lastread" && len(f) == 1 {
			num, err = c.LastRead()
			if err != nil {
				return err.Error(), true
			}
		} else if f[0] == "/jump" && len(f) == 2 {
			num, err = strconv.Atoi(f[1])
		}
		if err != nil || num <= 0 {
			return "/jump N | /lastread", true
		}
		var rows []chat.Entry
		if private {
			rows, err = n.EntriesFor(peer, num)
		} else {
			rows, err = c.Entries(num)
		}
		if err != nil {
			return err.Error(), true
		}
		if len(rows) == 0 || rows[len(rows)-1].Number != num || private && peer != n.Focus() {
			return chat.ErrReplyNumber.Error(), true
		}
		return fmt.Sprintf("#%d %s", num, rows[len(rows)-1].Text), true
	case "/schedule", "/remind", "/forward":
		n, ok := c.(*chat.Client)
		if !ok {
			return "Available in verified private chats only.", true
		}
		if f[0] == "/forward" {
			return m.forwardMessage(n, f), true
		}
		return planCommand(n, line, f), true
	}
	return "", false
}

func (m *messageManager) selectMessages(c managedChat, f []string) string {
	prior := m.selection
	m.selection = nil
	if len(f) == 2 && f[1] == "cancel" {
		return "Selection cleared."
	}
	if len(f) == 3 && f[1] == "delete" && f[2] == "confirm" {
		if prior == nil {
			return selectHelp
		}
		return result("Deleted selected messages. Linked devices sync on reconnect.", c.DeleteSelection(prior))
	}
	if len(f) < 2 || len(f) > 3 {
		return selectHelp
	}
	first, last := 0, 0
	day := ""
	if raw, ok := strings.CutPrefix(f[len(f)-1], "on:"); ok {
		if raw == "" {
			return selectHelp
		}
		day = raw
		f = f[:len(f)-1]
	}
	if len(f) == 2 {
		a, b, ok := strings.Cut(f[1], "-")
		if !ok {
			return selectHelp
		}
		first, _ = strconv.Atoi(a)
		last, _ = strconv.Atoi(b)
		if first <= 0 || last < first {
			return selectHelp
		}
	} else if len(f) != 1 {
		return selectHelp
	}
	s, err := c.SelectMessages(first, last, day)
	if err != nil {
		return err.Error()
	}
	m.selection = s
	return "Selected #" + s.Numbers() + "\nDelete on this device and linked devices? /select delete confirm within 1 minute."
}

func (m *messageManager) forwardMessage(n *chat.Client, f []string) string {
	preview := m.forward
	m.forward = nil
	if len(f) != 3 && len(f) != 4 {
		return forwardHelp
	}
	num, err := strconv.Atoi(f[1])
	if err != nil || num <= 0 {
		return forwardHelp
	}
	if len(f) == 4 {
		if f[3] != "confirm" || preview == nil {
			return forwardHelp
		}
		_, _, err = n.Forward(num, f[2], preview)
		return result("Forward saved in the recipient's queue.", err)
	}
	next, text, err := n.Forward(num, f[2], nil)
	if err != nil {
		return err.Error()
	}
	m.forward = next
	return fmt.Sprintf("%s\nTo %s · within 1 minute: /forward %d %s confirm", text, f[2], num, f[2])
}

func planTime(raw string, now time.Time) (time.Time, error) {
	if d, e := time.ParseDuration(raw); e == nil {
		return now.Add(d), nil
	}
	if at, e := time.Parse("15:04", raw); e == nil {
		t := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
		if !t.After(now) {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}

func planCommand(n *chat.Client, line string, f []string) string {
	peer := n.Focus()
	reminder := f[0] == "/remind"
	if len(f) == 1 || len(f) == 2 && f[1] == "list" || len(f) == 3 && f[1] == "cancel" {
		var cancel uint64
		if len(f) == 3 {
			var e error
			cancel, e = strconv.ParseUint(f[2], 10, 64)
			if e != nil || cancel == 0 {
				return planHelp
			}
		}
		text, e := n.Agenda(peer, reminder, cancel)
		return result(text, e)
	}
	if len(f) < 3 {
		return planHelp
	}
	num := 0
	raw := f[1]
	body := ""
	if reminder {
		if len(f) != 3 {
			return planHelp
		}
		num, _ = strconv.Atoi(f[1])
		if num <= 0 {
			return planHelp
		}
		raw = f[2]
	} else {
		body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), f[0])), raw))
	}
	at, e := planTime(raw, time.Now())
	if e != nil {
		return planHelp
	}
	id, e := n.Plan(peer, at, body, num)
	if e != nil {
		return e.Error()
	}
	return fmt.Sprintf("Scheduled %d · #%s · %s. Runs while unlocked or on next unlock. %s cancel %d", id, suffix(peer), at.Format(time.RFC3339), f[0], id)
}
