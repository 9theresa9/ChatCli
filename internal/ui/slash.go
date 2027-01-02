package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/extension"
)

type actionItem struct{ name, description string }

var homeActions = []actionItem{
	{"/wifi", "Private Wi-Fi chat"}, {"/room", "Open or create slot N"}, {"/rooms", "List saved rooms"}, {"/local", "Local test"}, {"/advanced", "Advanced mode"}, {"/avatar", "Change avatar"}, {"/name", "Rename your companion"}, {"/help", "Show help"}, {"/chats", "Saved contacts"}, {"/lock", "Lock private chats"}, {"/notify", notifyHelp}, {"/autolock", "Idle minutes or 0 to turn off"},
	{"/inbox", "All conversations · F4"}, {"/drafts", "Unlocked drafts"}, {"/lang", "zh | en"},
	{"/settings", "save or reset startup preferences"},
	{"/quit", "Quit ChatCli"},
}
var chatActions = []actionItem{{"/lang", "zh | en"}, {"/settings", "save or reset startup preferences"}, {"/paste", "Clipboard image preview"}, {"/queue", "Queued files"}, {"/deletefile", "N or all, then confirm"}, {"/send", "Send a file or picture"}, {"/reply", "Quote N and send a message"}, {"/search", "Search local history"}, {"/notify", notifyHelp}, {"/confirm", "Send previewed offer"}, {"/accept", "Accept file by number"}, {"/decline", "Decline file by number"}, {"/cancel", "Cancel transfer"}, {"/files", "Browse saved files"}, {"/view", "Preview image N"}, {"/export", "Export plaintext copy N"}, {"/home", "Go home"}, {"/help", "Show help"}, {"/quit", "Quit ChatCli"}}
var advancedActions = append([]actionItem{
	{"/status", "Connection status"}, {"/friends", "List friends"}, {"/addr", "Show address"}, {"/color", "Change color"}, {"/lan", "Choose adapter"}, {"/local", "Listen locally"}, {"/connect", "Connect to address"}, {"/disconnect", "Disconnect"}, {"/trust", "Trust a verified peer"}, {"/forget", "Remove friend"},
}, chatActions...)

func (u *roomUI) actions() []actionItem {
	items := []actionItem{{"/rooms", "List saved rooms"}, {"/room", "Switch to slot N"}, {"/leave", "Lock room and go home"}, {"/members", "List members"}, {"/history", "Browse or set count"}, {"/tail", "Show last N with -n"}, {"/latest", "Jump to latest"}, {"/unread", "Jump to first unread"}, {"/read", "Mark received #N read"}}
	if u.started && u.snapshot.Self == u.snapshot.Owner {
		items = append(items, actionItem{"/invite", "Invite someone"})
	}
	items = append(items, actionItem{"/background", "on | off · stay online after /home"}, actionItem{"/mention", "Member number and message"})
	items = append(items, groupActions...)
	return u.editor.withCustom(append(append(items, chatActions...), sharedActions...))
}
func (m *model) withCustom(items []actionItem) []actionItem {
	items = items[:len(items):len(items)]
	if m.console != nil {
		for _, c := range m.extensions.Commands() {
			items = append(items, actionItem{c.Name, c.Usage})
		}
	}
	return items
}

func (m *model) actions() []actionItem {
	if m.console != nil && m.Client != nil && m.Persistent() {
		base := append([]actionItem{{"/wifi", "Enable Wi-Fi or pair"}, {"/remember", "Trust current Wi-Fi on unlock"}}, chatActions...)
		if m.easy == nil {
			base = advancedActions
		}
		base = append(slices.Clone(base), sharedActions...)
		return m.withCustom(append([]actionItem{{"/filelimit", "8 | 32 | 64 MiB · direct files"}, {"/folder", "ABS_PATH · preview batch"}, {"/schedule", "Time and text | list | cancel ID"}, {"/remind", "N time | list | cancel ID"}, {"/forward", "N full peer ID · preview first"}, {"/mirror", "[end] | N delete confirm"}, {"/timeline", "[page] local and linked history"}, {"/unread", "Jump to first unread"}, {"/lock", "Lock private chats"}, {"/chats", "List or select with N"}, {"/relay", "id | via H [K] | allow/usage A B | off"}, {"/read", "Mark received #N read"}, {"/history", "Show recent messages"}, {"/earlier", "Show page ending at N"}}, base...))
	}
	if m.easy == nil {
		return m.withCustom(advancedActions)
	}
	return m.withCustom(chatActions)
}

func (m *model) matches(items []actionItem) ([]actionItem, bool) {
	q := strings.TrimSpace(string(m.input))
	if !strings.HasPrefix(q, "/") || strings.HasPrefix(q, "//") {
		return nil, false
	}
	var result []actionItem
	reserved := extension.Reserved(q)
	for _, item := range items {
		if item.name == q {
			return []actionItem{item}, true
		}
		if strings.HasPrefix(item.name, q) && (!reserved || extension.Reserved(item.name)) {
			result = append(result, item)
		}
	}
	return result, true
}
func (m *model) clearDraft() { m.input = nil; m.pos = 0; m.overflow = false; m.highlight = 0 }
func unescape(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "//") {
		return strings.Replace(line, "//", "/", 1)
	}
	return line
}

// Only chat editors and the launcher opt in. Forms, including passwords,
// never call this function. Unknown slash input is consumed locally.
func (m *model) slash(k tea.KeyPressMsg, items []actionItem) (string, bool) {
	options, open := m.matches(items)
	if !open {
		return "", false
	}
	n := len(options)
	if m.highlight >= n {
		m.highlight = 0
	}
	switch k.Code {
	case tea.KeyEsc:
		m.clearDraft()
	case tea.KeyUp, tea.KeyDown:
		if n > 0 {
			step := 1
			if k.Code == tea.KeyUp {
				step = -1
			}
			m.highlight = (m.highlight + step + n) % n
		}
	case tea.KeyTab:
		if n > 0 && !m.overflow {
			name := options[m.highlight].name
			m.clearDraft()
			m.insert(name)
		}
	case tea.KeyEnter:
		if m.overflow {
			return "", false
		}
		name := strings.TrimSpace(string(m.input))
		if n > 0 {
			name = options[m.highlight].name
		}
		m.clearDraft()
		return name, true
	default:
		m.highlight = 0
		return "", false
	}
	return "", true
}

func (m *model) commandView(title string, rows []string, items []actionItem, status string) tea.View {
	if m.pathMode {
		return compose(m, title, append(rows, "Esc Cancel   Enter preview"), "Path > ")
	}
	edit := *m
	w, h := max(1, m.width), max(1, m.height)
	prompt := paint(m.plain, sky, "❯ ")
	if m.plain {
		prompt = "> "
	}
	if m.overflow {
		prompt = "Ctrl+U > "
	}
	if h >= 7 {
		edit.height = h - 2
	}
	v := compose(&edit, title, rows, prompt)
	lines := strings.Split(v.Content, "\n")
	y := len(lines) - 1
	if len(m.input) == 0 && !m.overflow && w >= 22 {
		lines[y] += paint(m.plain, muted, "Type / for commands")
	}
	if matches, open := m.matches(items); open {
		status = "↑↓ Select   Tab Complete   Enter Run   Esc Cancel"
		if w < 53 {
			status = "↑↓  Tab  Enter  Esc Cancel"
		}
		if m.plain {
			status = "Up/Dn Tab Enter Esc Cancel"
		}
		limit := max(0, min(len(matches), y-2))
		hi := min(m.highlight, len(matches)-1)
		start := max(0, hi-limit+1)
		if len(matches) == 0 && y > 1 {
			hint := "  Unknown command · Esc Close"
			fields := strings.Fields(string(m.input))
			for _, item := range items {
				if item.name == fields[0] {
					hint = "  " + item.description + " · Enter to run"
					break
				}
			}
			lines[y-2] = paint(m.plain, muted, hint)
		}
		for i, item := range matches[start : start+limit] {
			marker := "  "
			ink := muted
			if start+i == hi {
				marker = "> "
				ink = sky
			}
			lines[y-1-limit+i] = paint(m.plain, ink, marker+fmt.Sprintf("%-11s", item.name)+" "+item.description)
		}
	}
	if h >= 7 {
		lines = append(lines, rule(m.plain, w), paint(m.plain, muted, "  "+status))
	}
	v.Content = bounded(lines, w)
	v.Cursor.Y = y
	return v
}
