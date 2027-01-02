package ui

import (
	"strings"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
)

// Count complete rendered messages from the bottom of the previous frame.
// Menus, notices, file prompts and detached sessions never produce receipts.
func (m *model) readBudget() int {
	if m.blurred || m.overlay != "" || m.pathMode || m.picker != nil || m.overflow || strings.HasPrefix(string(m.input), "/") || m.width < 10 {
		return 0
	}
	h := m.height
	if h >= 7 {
		h -= 2
	}
	top, bottom := 1, h-1
	if h >= 8 {
		top = 2
	}
	if h >= 5 {
		bottom--
	}
	return max(0, bottom-top)
}
func (m *model) lineCount(line string) int {
	return strings.Count(ansi.Hardwrap(line, max(1, m.width-1), true), "\n") + 1
}
func (m *model) readVisible() {
	if m.console == nil || m.Client == nil || m.shownPeer == "" || m.shownPeer != m.Focus() || m.contactPage == contactList || m.easy != nil && m.easy.stage != chatting {
		return
	}
	budget := m.readBudget()
	budget -= len(m.fileRows(nil, m.Transfers()))
	if budget <= 0 {
		return
	}
	budget -= m.lineCount(strings.Join(m.history, "\n"))
	if len(m.shown) > 0 && m.shown[0].Number > 1 {
		budget -= m.lineCount(earlierHint(m.shown[0].Number))
	}
	for i := len(m.shown) - 1; i >= 0; i-- {
		row := m.shown[i]
		budget -= m.lineCount(directLine(row, m.plain))
		if budget < 0 {
			break
		}
		if !row.Sent && !row.Recalled && row.State != "Read" {
			m.MarkSeen(m.shownPeer, row.Number)
		}
	}
}
func (u *roomUI) readVisible() {
	if u.page != talking || u.room == nil || u.snapshot.Problem != "" {
		return
	}
	budget := u.editor.readBudget() - len(u.editor.fileRows(nil, u.room.Files))
	if u.note != "" {
		budget -= u.editor.lineCount("  " + u.note)
	}
	if budget <= 0 {
		return
	}
	offset := u.offset
	if u.end == 0 {
		offset = 0
	}
	for i := len(u.snapshot.Posts) - 1; i >= 0; i-- {
		p := u.snapshot.Posts[i]
		lines := u.editor.lineCount(u.postLine(p))
		if offset >= lines {
			offset -= lines
			continue
		}
		budget -= lines - offset
		if budget < 0 {
			break
		}
		if offset == 0 && p.Author != u.snapshot.Self && !p.Seen && !p.Recalled {
			u.room.MarkRead(p.Number)
		}
		offset = 0
	}
}
func directLine(r chat.DirectRow, plain bool) string {
	side := "Peer"
	if r.Sent {
		side = "Me"
	}
	return messageLine(plain, int(r.Color), r.Number, r.At, side+" "+named(r.Name, renderCode(r.Text, plain)), strings.TrimSpace(r.State+" "+r.Label()))
}
