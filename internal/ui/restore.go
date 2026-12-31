package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

var restoreOptions = []struct{ label, detail string }{
	{"Show no history", "Only new messages."},
	{"Last 50", "Show up to 50 messages."},
	{"Custom count", "Enter a message count."},
	{"All", "Read older pages on demand."},
}

func (u *roomUI) restoreView() tea.View {
	m := u.editor
	if u.page == customCount {
		rows := []string{"  Number of messages (0 or more)", "  Enter apply   Esc back"}
		if u.note != "" {
			rows = append(rows, "  "+u.note)
		}
		return compose(&m, "  Custom count", rows, "  Count > ")
	}
	lines := make([]string, max(1, m.height))
	put := func(i int, s string) {
		if i >= 0 && i < len(lines) {
			lines[i] = "  " + s
		}
	}
	top := max(0, (m.height-10)/2)
	put(top, paint(m.plain, sky, "Restore local history"))
	put(top+1, fmt.Sprintf("%d saved  -  session only", u.snapshot.Total))
	for i, item := range restoreOptions {
		text := "  " + item.label
		if i == u.selection {
			text = paint(m.plain, sky, "> "+item.label)
		}
		put(top+3+i, text)
	}
	put(top+7, restoreOptions[u.selection].detail)
	put(top+8, "Up/Dn  Enter open  Esc lock")
	return canvas(lines, max(1, m.width), m.plain)
}
func (u *roomUI) restoreKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if u.page == customCount {
		switch k.Code {
		case tea.KeyEsc:
			u.page = restore
			u.note = ""
			u.reset()
		case tea.KeyEnter:
			n, ok := parseCount(string(u.editor.input))
			if !ok || u.editor.overflow {
				u.note = "Enter a nonnegative number."
				u.reset()
				return u, nil
			}
			u.reset()
			u.page = connection
			u.limit(n)
		default:
			u.editor.edit(k)
		}
		return u, nil
	}
	switch k.Code {
	case tea.KeyUp:
		u.selection = (u.selection + len(restoreOptions) - 1) % len(restoreOptions)
	case tea.KeyDown:
		u.selection = (u.selection + 1) % len(restoreOptions)
	case tea.KeyEsc:
		return u.exit()
	case tea.KeyEnter:
		if u.selection == 2 {
			u.page = customCount
			return u, nil
		}
		u.page = connection
		switch u.selection {
		case 0:
			u.limit(0)
		case 1:
			u.limit(50)
		case 3:
			u.limit(-1)
		}
	}
	return u, nil
}
func parseCount(s string) (int, bool) {
	n, e := strconv.ParseUint(strings.TrimSpace(s), 10, strconv.IntSize-1)
	return int(n), e == nil
}

// The lower bound is absolute. New records are always visible after a change.
func (u *roomUI) limit(n int) {
	u.first = 0
	if n >= 0 {
		u.first = max(0, u.room.Count()-n)
	}
	u.end = 0
	u.offset = 0
	u.note = ""
	u.refresh()
}

var commandHelp = map[string]string{
	"/history": "/history [N | all | --all]   No argument: scroll back. 0: new only.",
	"/tail":    "/tail -n N   Show the last N messages. Use 0 for new only.",
	"/send":    "/send [path]   Preview a local file up to 8 MiB. /confirm to offer.",
}

func (u *roomUI) historyCommand(line string) bool {
	f := strings.Fields(line)
	if len(f) == 0 || (f[0] != "/history" && f[0] != "/tail") {
		return false
	}
	u.note = ""
	switch {
	case line == "/history":
		u.scroll(true)
	case len(f) == 2 && f[0] == "/history" && (f[1] == "all" || f[1] == "--all"):
		u.limit(-1)
	case len(f) == 2 && f[0] == "/history" || len(f) == 3 && f[0] == "/tail" && f[1] == "-n":
		if n, ok := parseCount(f[len(f)-1]); ok {
			u.limit(n)
		} else {
			u.note = commandHelp[f[0]]
		}
	default:
		u.note = commandHelp[f[0]]
	}
	return true
}
