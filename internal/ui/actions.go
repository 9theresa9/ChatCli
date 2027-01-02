package ui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

const actionHelp = "/edit N text · /recall N · /thread N [text] · /react N emoji · /readers N\n/star N · /unstar N · /stars [end] · /delete N|all confirm · /burn SECONDS\n/pin on|off · /mute on|off · /diag · /autolock MINUTES · /device id · /device link ID confirm\n/queue · /paste · /deletefile N|all confirm · /ai (preview, config, test) · /bot stats\n" + "/files [N] [date:YYYY-MM-DD] [type:picture|file] [peer:ID] · /fileexpiry off|DAYS confirm\n" + codeHelp + "\n/jump N · /lastread · /clear · " + selectHelp

var sharedActions = []actionItem{
	{"/bundle", "LANG ABS_PATH | ABS_PATH · preview code"}, {"/comment", "N LINE text"}, {"/codeview", "N [first line]"}, {"/snippets", "[end] · starred code"}, {"/fileexpiry", "off or DAYS confirm · local attachments"},
	{"/jump", "Show message N"}, {"/lastread", "Show the last read position"}, {"/select", "Range or date · preview before deletion"}, {"/clear", "Review deletion options"},
	{"/edit", "N new message"}, {"/recall", "N · withdraw your message"}, {"/react", "N emoji or - to remove"}, {"/thread", "N [reply] · show thread or reply"}, {"/star", "N · save locally"}, {"/unstar", "N · remove favorite"}, {"/stars", "[ending number] · local favorites"}, {"/pin", "on | off"}, {"/mute", "on | off"}, {"/delete", "N | all, then confirm · linked devices"}, {"/readers", "N · read and unread"}, {"/burn", "0..86400 seconds after reading"}, {"/device", "id | link ID confirm | unlink ID"}, {"/diag", "Local connection status"}, {"/autolock", "0..1440 idle minutes"}, {"/ai", "Preview tasks, config or test"}, {"/code", "LANG text"}, {"/codefile", "LANG absolute_path"}, {"/codeconfirm", "Send code preview"}, {"/codecancel", "Discard code preview"}, {"/copy", "N · plaintext clipboard"},
}

type conversation interface {
	Change(string, int, string) error
	Preference(string, bool) error
	Delete(int) error
	Star(int, bool) error
	Readers(int) (string, error)
	Entries(int) ([]chat.Entry, error)
	LinkDevice(string, bool) error
	Burn(int) error
	Diagnostics() string
}

func result(msg string, err error) string {
	if err != nil {
		return err.Error()
	}
	return msg
}
func (u *console) conversationAction(c conversation, line string) (string, bool) {
	if text, ok := u.codeTools(c, line); ok {
		return text, true
	}
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", false
	}
	cmd := f[0]
	arg := ""
	if len(f) > 1 {
		arg = f[1]
	}
	num, _ := strconv.Atoi(arg)
	body := ""
	if len(f) > 2 {
		body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(line, cmd)), arg))
	}
	switch cmd {
	case "/clear":
		return "Current conversation · deletion also syncs to linked devices.\n/delete N confirm · /delete all confirm\n" + selectHelp + "\n/deletefile N|all confirm · local attachments only. Scheduled sends are separate.", true
	case "/diag":
		return c.Diagnostics(), true
	case "/pin", "/mute":
		if len(f) == 2 && (arg == "on" || arg == "off") {
			return result(cmd+" "+arg, c.Preference(cmd[1:], arg == "on")), true
		}
	case "/device":
		if len(f) == 4 && arg == "link" && f[3] == "confirm" {
			return result("Device authorized locally. Repeat on the other device.", c.LinkDevice(f[2], true)), true
		}
		if len(f) == 3 && arg == "unlink" {
			return result("Link removed. Existing copies remain.", c.LinkDevice(f[2], false)), true
		}
		return "Own computers only. /device link FULL_ID confirm authorizes history and deletion sync. /device unlink FULL_ID", true
	case "/burn":
		if n, err := strconv.Atoi(arg); len(f) == 2 && err == nil && n >= 0 && n <= 86400 {
			return result(fmt.Sprintf("Auto-delete new reads after %d seconds (0 disables).", n), c.Burn(n)), true
		}
	case "/delete":
		if len(f) == 3 && f[2] == "confirm" && (arg == "all" || num > 0) {
			return result("Deleted from history. Linked devices sync on reconnect.", c.Delete(num)), true
		}
		return "Delete from this chat and linked computers? /delete N confirm or /delete all confirm. Files are separate.", true
	case "/star", "/unstar":
		if len(f) == 2 && num > 0 {
			return result("Favorites updated.", c.Star(num, cmd == "/star")), true
		}
	case "/readers":
		if len(f) == 2 && num > 0 {
			v, e := c.Readers(num)
			return result(v, e), true
		}
	case "/thread", "/stars", "/copy":
		if cmd == "/thread" && num > 0 && body != "" {
			if _, room := c.(*chat.Room); room {
				body = chat.RoomText(u.name, body)
			}
			return result("Thread reply saved.", c.Change("thread", num, body)), true
		}
		if len(f) > 2 || num <= 0 && (cmd != "/stars" || arg != "") {
			break
		}
		rows, e := c.Entries(num)
		if e != nil {
			return e.Error(), true
		}
		var matches []string
		if cmd != "/stars" {
			if len(rows) == 0 || rows[len(rows)-1].Number != num || rows[len(rows)-1].Recalled {
				return chat.ErrReplyNumber.Error(), true
			}
			root := rows[len(rows)-1]
			if cmd == "/copy" {
				return result("Copied to plaintext clipboard.", copyText(root.Text)), true
			}
			matches = append(matches, fmt.Sprintf("#%d %s", num, root.Text))
			rows, e = c.Entries(0)
			if e != nil {
				return e.Error(), true
			}
			for _, row := range rows {
				if row.Thread == root.Target {
					matches = append(matches, fmt.Sprintf("  #%d %s", row.Number, row.Text))
				}
			}
		} else {
			for _, row := range rows {
				if row.Starred {
					matches = append(matches, fmt.Sprintf("#%d %s", row.Number, row.Text))
				}
			}
		}
		if len(matches) == 0 {
			return "No matches on this page (100 records).", true
		}
		return strings.Join(matches, "\n"), true
	case "/edit", "/recall", "/react":
		if num > 0 && (cmd == "/recall" && len(f) == 2 || cmd != "/recall" && body != "") {
			return result("Change saved.", c.Change(cmd[1:], num, body)), true
		}
	default:
		return "", false
	}
	return actionHelp, true
}

func (u *console) privateTools(line string) (string, bool) {
	if text, ok := u.manage.command(u.Client, line); ok {
		return text, true
	}
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", false
	}
	switch f[0] {
	case "/device":
		if len(f) == 2 && f[1] == "id" {
			return u.Self(), true
		}
	case "/unread":
		for _, item := range u.Chats() {
			if item.ID == u.Focus() && item.FirstUnread > 0 {
				rows, e := u.History(item.FirstUnread+9, 10)
				if e != nil {
					return e.Error(), true
				}
				return fmt.Sprintf("First unread #%d\n", item.FirstUnread) + directLines(rows, u.plain), true
			}
		}
		return "No unread messages.", true
	case "/mirror":
		end := 0
		if len(f) > 1 {
			end, _ = strconv.Atoi(f[1])
		}
		remove := len(f) == 4 && f[2] == "delete" && f[3] == "confirm"
		if len(f) > 1 && (end <= 0 || len(f) != 2 && !remove) {
			return "/mirror [end] or /mirror N delete confirm", true
		}
		text, e := u.Copies(end, remove)
		return result(text, e), true
	case "/ai":
		run, status := u.prepareAI(line, u.Focus(), u.Client)
		if run == nil {
			return status, true
		}
		return run(context.Background()), true
	}
	id := u.Focus()
	if text, ok := u.codeBlock(line, id, func(text string) error {
		if msg := u.SendTo(id, text); msg != "" {
			return errors.New(msg)
		}
		return nil
	}); ok {
		return text, true
	}
	return u.conversationAction(u.Client, line)
}

func (u *roomUI) roomTools(line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) == 0 || u.room == nil {
		return "", false
	}
	if text, ok := u.editor.manage.command(u.room, line); ok {
		return text, true
	}
	if text, ok := u.groupTools(line); ok {
		return text, true
	}
	if line == "/device id" {
		return "Your room device ID: " + u.snapshot.Self, true
	}
	if f[0] == "/mention" {
		if len(f) < 3 {
			return "/mention MEMBER_NUMBER text (see /members)", true
		}
		n, _ := strconv.Atoi(f[1])
		if n < 1 || n > len(u.snapshot.Members) {
			return "Invalid member number.", true
		}
		id := u.snapshot.Members[n-1].ID
		return result("Mention sent.", u.room.Send(chat.RoomText(u.editor.name, "@"+id+" "+strings.Join(f[2:], " ")))), true
	}
	if text, ok := u.editor.codeBlock(line, u.snapshot.Self, func(text string) error { return u.room.Send(chat.RoomText(u.editor.name, text)) }); ok {
		return text, true
	}
	return u.editor.conversationAction(u.room, line)
}

type aiResult struct {
	job         context.Context
	scope, text string
}

func (m *model) askAI(line, scope string, c conversation) tea.Cmd {
	if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "/ai" && fields[1] == "cancel" {
		if m.cancelAI == nil {
			if m.console != nil && m.pendingAI != nil {
				m.stopAI()
				m.overlay = "AI preview discarded."
				return nil
			}
			m.overlay = "No AI request running."
			return nil
		}
		m.stopAI()
		m.overlay = "AI stopped. Already shared data cannot be recalled."
		return nil
	}
	if m.cancelAI != nil {
		m.overlay = "AI busy. Use /ai cancel to stop."
		return nil
	}
	if m.Client != nil && scope != m.shownPeer {
		m.overlay = "Conversation changed. Check the chat and try again."
		return nil
	}
	run, status := m.prepareAI(line, scope, c)
	if m.Client != nil && scope != m.Focus() {
		m.pendingAI = nil
		m.overlay = "Conversation changed. Check the chat and try again."
		return nil
	}
	if run == nil {
		m.overlay = status
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.aiJob = ctx
	m.cancelAI = cancel
	m.overlay = "AI running… /ai cancel"
	return func() tea.Msg {
		defer cancel()
		return aiResult{ctx, scope, run(ctx)}
	}
}
func (m *model) finishAI(v aiResult, scope string) {
	if v.job == m.aiJob && v.job != nil {
		m.aiJob = nil
		m.cancelAI = nil
		if scope == v.scope {
			m.overlay = v.text
		}
	}
}
func (m *model) stopAI() {
	if m.console != nil {
		m.pendingAI = nil
	}
	if m.cancelAI != nil {
		m.cancelAI()
		m.aiJob = nil
		m.cancelAI = nil
	}
}
