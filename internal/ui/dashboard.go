package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
)

type destination struct {
	chat.Conversation
	slot          int
	draft, locked bool
}

func (l *launch) inbox(drafts bool) {
	slots, err := chat.RoomSlots(l.dir)
	if err != nil {
		l.notice = "Cannot list rooms."
		return
	}
	var list []destination
	if l.background != nil {
		chats := l.background.Chats()
		if !drafts && len(chats) == 0 {
			list = append(list, destination{Conversation: chat.Conversation{Name: l.idle.tr("Private chats", "私聊")}})
		}
		for _, c := range chats {
			text, err := l.background.Draft(c.ID, nil)
			if err != nil {
				l.notice = "Cannot read drafts."
				return
			}
			if !drafts || text != "" {
				list = append(list, destination{Conversation: c, draft: text != ""})
			}
		}
	} else if !drafts {
		list = append(list, destination{locked: true})
	}
	for _, slot := range slots {
		d := destination{slot: slot, locked: true}
		if l.owner != nil && l.owner.roomAccess[slot] && l.owner.rooms[slot] != nil {
			r := l.owner.rooms[slot]
			d.Conversation, err = r.Summary()
			if err != nil {
				l.notice = "Cannot read room."
				return
			}
			value, err := r.Draft(r.Self(), nil)
			if err != nil {
				l.notice = "Cannot read drafts."
				return
			}
			d.draft, d.locked = value != "", false
		}
		if !drafts || d.draft {
			list = append(list, d)
		}
	}
	if len(list) == 0 {
		l.notice = l.idle.tr("No drafts in unlocked conversations.", "已解锁的会话中没有草稿。")
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if a.locked != b.locked {
			return !a.locked
		}
		return a.Updated > b.Updated
	})
	l.destinations, l.selectedRow = list, 0
}

func (l *launch) inboxKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(l.destinations)
	switch k.Code {
	case tea.KeyUp:
		l.selectedRow = (l.selectedRow + n - 1) % n
	case tea.KeyDown:
		l.selectedRow = (l.selectedRow + 1) % n
	case tea.KeyEsc, tea.KeyF4:
		l.destinations = nil
	case tea.KeyEnter:
		d := l.destinations[l.selectedRow]
		l.destinations = nil
		if d.slot != 0 {
			return l.route(fmt.Sprintf("/room %d", d.slot))
		}
		l.target = d.ID
		return l.route("/chats")
	}
	return l, nil
}

// Resolve Enter against the displayed snapshot, even when new messages
// reorder the underlying inbox. Locked slots never disclose their labels.
func (l *launch) dashboard(w, h int) tea.View {
	tr := l.idle.tr
	lines := make([]string, h)
	lines[0] = "  ChatCli  /  " + tr("Inbox", "全部会话")
	start := max(0, l.selectedRow-max(1, h-4)+1)
	for i := start; i < len(l.destinations) && i-start+2 < h-1; i++ {
		d := l.destinations[i]
		name := d.Name
		if d.slot != 0 {
			name = fmt.Sprintf("#%d %s", d.slot, name)
		} else if d.locked {
			name = tr("Private chats", "私聊")
		}
		if d.locked {
			name += tr(" [locked]", " [已锁定]")
		}
		if d.Pinned {
			name = tr("[pin] ", "[置顶] ") + name
		}
		if d.Online {
			name = "● " + name
		}
		if d.Unread > 0 {
			name += fmt.Sprintf(" +%d", d.Unread)
		}
		if d.draft {
			name += tr(" [draft]", " [草稿]")
		}
		if w >= 58 {
			name = ansi.Truncate(name, 30, "…")
			name += strings.Repeat(" ", 32-ansi.StringWidth(name)) + "│ " + d.Preview
		}
		if i == l.selectedRow {
			name = paint(l.plain, sky, "> "+name)
		} else {
			name = "  " + name
		}
		lines[i-start+2] = name
	}
	if h > 1 {
		lines[h-1] = tr("  Up/Down select   Enter open   Esc back", "  ↑↓ 选择   Enter 打开   Esc 返回")
	}
	return canvas(lines, w, l.plain)
}
