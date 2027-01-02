package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/chat"
)

func inboxStatus(c *chat.Client) string {
	if c == nil {
		return ""
	}
	unread, files, online := 0, 0, 0
	for _, p := range c.Chats() {
		unread += p.Unread
		if p.Invitation {
			files++
		}
		if p.Online {
			online++
		}
	}
	return fmt.Sprintf("/chats  %d online  %d unread  %d offers", online, unread, files)
}

// Numbers refer to the last explicitly displayed list, even if another
// conversation receives a message while the user is choosing.
func (u *console) privateCommand(line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return "", false
	}
	if f[0] == "/search" {
		return u.search(line), true
	}
	if u.Client == nil || !u.Persistent() {
		return "", false
	}
	if text, ok := u.privateTools(line); ok {
		return text, true
	}
	switch f[0] {
	case "/timeline":
		page := 1
		if len(f) == 2 {
			page, _ = strconv.Atoi(f[1])
		}
		if len(f) > 2 || page <= 0 {
			return "/timeline [page]", true
		}
		return result(u.Timeline(u.Focus(), page)), true
	case "/relay":
		return u.Relay(f[1:]), true
	case "/remember":
		if len(f) == 1 {
			return u.RememberWiFi(true), true
		}
		if len(f) == 2 && f[1] == "off" {
			return u.RememberWiFi(false), true
		}
		return "Use /remember or /remember off", true
	case "/chats", "/contacts", "/chat":
		if len(f) == 1 {
			u.list = u.Chats()
			if len(u.list) == 0 {
				return "No paired contacts. Pair with /wifi first.", true
			}
			rows := []string{"Select with /chats N. Names are self-reported."}
			for i, p := range u.list {
				state := "offline"
				if p.Online {
					state = "online"
				}
				if p.Invitation {
					state += " + file"
				}
				rows = append(rows, fmt.Sprintf("%d  %s #%s  %s  %d unread  %s", i+1, contactName(p), suffix(p.ID), state, p.Unread, p.Preview))
			}
			return strings.Join(rows, "\n"), true
		}
		i, e := strconv.Atoi(f[1])
		if len(f) != 2 || e != nil || i < 1 || i > len(u.list) || !u.SelectPeer(u.list[i-1].ID) {
			return "List contacts with /chats, then /chats N.", true
		}
		return "Selected #" + suffix(u.Focus()) + "   /history   /read N", true
	case "/read":
		if len(f) == 2 {
			if i, e := strconv.Atoi(f[1]); e == nil && u.MarkRead(i) {
				return "Marked read", true
			}
		}
		return "Use /read N for a received message.", true
	case "/history", "/earlier", "/tail":
		n, end := 50, 0
		switch {
		case f[0] == "/earlier" && len(f) == 2:
			end, _ = strconv.Atoi(f[1])
			if end < 1 {
				return "Use /earlier N", true
			}
		case f[0] == "/history" && len(f) == 1:
		case f[0] == "/history" && len(f) == 2 || f[0] == "/tail" && len(f) == 3 && f[1] == "-n":
			var ok bool
			n, ok = parseCount(f[len(f)-1])
			if !ok {
				return "Use /history N or /tail -n N (up to 100 per page).", true
			}
		default:
			return "Use /history N or /earlier N.", true
		}
		rows, e := u.History(end, n)
		if e != nil {
			return "History unavailable. Check your backup.", true
		}
		return directLines(rows, u.plain), true
	}
	return "", false
}
func earlierHint(n int) string { return fmt.Sprintf("Earlier: /earlier %d", n-1) }
func directLines(rows []chat.DirectRow, plain bool) string {
	var lines []string
	for _, r := range rows {
		lines = append(lines, directLine(r, plain))
	}
	if len(rows) > 0 && rows[0].Number > 1 {
		lines = append(lines, earlierHint(rows[0].Number))
	}
	return strings.Join(lines, "\n")
}
func (m *model) refreshInbox() {
	if m.console == nil || m.Client == nil || !m.Persistent() {
		return
	}
	rev := m.Revision()
	if rev == m.revision && (m.nextExpiry == 0 || time.Now().Unix() < m.nextExpiry) {
		return
	}
	m.revision = rev
	if m.contactPage == contactList && m.easy != nil {
		m.updateContacts()
	}
	id := m.Focus()
	rows, e := m.History(0, 50)
	if m.Focus() != id {
		m.shown = nil
		m.shownPeer = ""
		m.transcript = ""
		return
	}
	m.shown, m.shownPeer = rows, id
	m.nextExpiry = 0
	for _, r := range rows {
		if r.State == "Queued" && (m.nextExpiry == 0 || r.QueuedUntil < m.nextExpiry) {
			m.nextExpiry = r.QueuedUntil
		}
	}
	m.transcript = directLines(rows, m.plain)
	if e != nil {
		m.transcript = "Cannot read history. Check your backup."
	}
}

func (m *model) showContacts() {
	m.stopAI()
	m.pendingCode = nil
	m.SelectPeer("")
	m.contactPage = contactList
	m.history = nil
	m.overlay = ""
	m.refreshInbox()
	m.contactIndex = 0
	if m.easy != nil {
		m.list = m.Chats()
	} else {
		m.add(m.command("/chats"))
	}
}

type contactPage uint8

const (
	noContacts contactPage = iota
	contactList
	contactThread
)

func (m *model) inboxCommand(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	cmd := fields[0]
	if cmd == "/search" {
		m.overlay = m.search(line)
		return true
	}
	if cmd == "/reply" {
		_, err := m.reply(line)
		m.overlay = ""
		if err != nil {
			m.overlay = err.Error()
		} else {
			m.history = nil
			m.refreshInbox()
		}
		return true
	}
	if !m.Persistent() {
		return false
	}
	contact := cmd == "/chats" || cmd == "/contacts" || cmd == "/chat"
	if contact && len(fields) == 1 {
		m.showContacts()
		return true
	}
	switch cmd {
	case "/bundle", "/comment", "/codeview", "/snippets", "/select", "/forward", "/schedule", "/remind", "/delete", "/jump", "/lastread", "/timeline":
		if m.shownPeer != "" && m.shownPeer != m.Focus() {
			m.overlay = "Conversation changed. Check the chat and try again."
			return true
		}
	}
	result, handled := m.privateCommand(line)
	if !handled {
		return false
	}
	if m.easy != nil && m.contactPage == contactList && m.Focus() == "" {
		m.overlay = result
		return true
	}
	if contact {
		m.pendingCode = nil
		m.stopAI()
	}
	if contact && m.Focus() != "" {
		m.contactPage = contactThread
	}
	switch cmd {
	case "/select":
		m.history = nil
		m.refreshInbox()
		m.overlay = result
		return true
	case "/codeview", "/snippets", "/jump", "/clear", "/lastread", "/schedule", "/remind", "/forward", "/timeline", "/unread", "/mirror", "/stars", "/thread", "/history", "/earlier", "/tail":
		m.overlay = result
		return true
	}
	m.history = nil
	m.overlay = ""
	m.refreshInbox()
	m.add(result)
	return true
}

func (m *model) backFromContact() bool {
	if m.contactPage == contactThread {
		m.showContacts()
		return true
	}
	if m.contactPage == contactList && m.fromBrowse {
		m.contactPage = noContacts
		m.fromBrowse = false
		m.history = nil
		m.easy.stage = browse
		return true
	}
	return false
}
