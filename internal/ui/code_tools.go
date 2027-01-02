package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
)

const codePage = 8

func (u *console) codeTools(c conversation, line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", false
	}
	cmd := fields[0]
	switch cmd {
	case "/codeview", "/comment", "/snippets":
	default:
		return "", false
	}
	if c == nil {
		return "Open an unlocked conversation first.", true
	}
	n, start := 0, 1
	if len(fields) > 1 {
		var err error
		n, err = strconv.Atoi(fields[1])
		if err != nil || n < 1 {
			return codeHelp, true
		}
	}
	if cmd == "/snippets" {
		if len(fields) > 2 {
			return codeHelp, true
		}
	} else {
		if n == 0 || cmd == "/comment" && len(fields) < 4 || cmd == "/codeview" && len(fields) > 3 {
			return codeHelp, true
		}
		if len(fields) > 2 {
			var err error
			start, err = strconv.Atoi(fields[2])
			if err != nil || start < 1 {
				return codeHelp, true
			}
		}
	}
	rows, err := c.Entries(n)
	if err != nil {
		return err.Error(), true
	}
	if cmd == "/snippets" {
		return snippets(rows), true
	}
	if len(rows) == 0 || rows[len(rows)-1].Number != n || rows[len(rows)-1].Recalled {
		return chat.ErrReplyNumber.Error(), true
	}
	_, lang, source, ok := parseCode(rows[len(rows)-1].Text)
	if !ok {
		return "Choose a code message.", true
	}
	count := strings.Count(source, "\n") + 1
	if start > count {
		return fmt.Sprintf("Choose a line from 1 to %d.", count), true
	}
	if cmd == "/comment" {
		body := strings.TrimSpace(line)
		for _, word := range fields[:3] {
			body = strings.TrimSpace(strings.TrimPrefix(body, word))
		}
		body = fmt.Sprintf("L%d: %s", start, body)
		if !textsafe.Printable(body, network.MaxText) {
			return "Use a shorter, printable comment.", true
		}
		if _, room := c.(*chat.Room); room {
			body = chat.RoomText(u.name, body)
		}
		return result("Code comment saved.", c.Change("thread", n, body)), true
	}
	lines := codeLines(lang, source, u.plain)
	end := min(count, start+codePage-1)
	view := []string{fmt.Sprintf("#%d [%s] lines %d–%d of %d", n, lang, start, end, count)}
	for i := start; i <= end; i++ {
		view = append(view, fmt.Sprintf("%3d | %s", i, lines[i-1]))
	}
	if end < count {
		view = append(view, fmt.Sprintf("/codeview %d %d", n, end+1))
	}
	return strings.Join(view, "\n"), true
}

// Scan only the existing local history page. Stars refer to original
// messages, so recalls and edits cannot leave a stale second copy.
func snippets(rows []chat.Entry) string {
	var view []string
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if !row.Starred || row.Recalled {
			continue
		}
		_, lang, body, ok := parseCode(row.Text)
		if !ok {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
		sample := ansi.Truncate(strings.ReplaceAll(first, "\t", "    "), 56, "…")
		view = append(view, fmt.Sprintf("#%d [%s] %s", row.Number, lang, sample))
		if len(view) == codePage {
			if row.Number > 1 {
				view = append(view, fmt.Sprintf("Earlier: /snippets %d", row.Number-1))
			}
			break
		}
	}
	if len(view) == 0 {
		return "No starred code on this page. Use /star N or /snippets END."
	}
	return strings.Join(view, "\n")
}
