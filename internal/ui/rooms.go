package ui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

const roomHelp = "/rooms lists saved slots. /room N opens or sets up slot 1-99. /unread jumps to first unread. /leave locks this room."

func roomNumber(line string) (int, bool) {
	f := strings.Fields(line)
	if len(f) == 1 && f[0] == "/room" {
		return 1, true
	}
	if len(f) != 2 || f[0] != "/room" {
		return 0, false
	}
	n, err := strconv.ParseUint(f[1], 10, 8)
	return int(n), err == nil && n > 0 && n <= chat.MaxRoomSlot
}

func roomList(dir string, owner *Session, active *roomUI) string {
	slots, err := chat.RoomSlots(dir)
	if err != nil {
		return "Cannot list rooms. Check storage and permissions."
	}
	if len(slots) == 0 {
		return "No saved rooms. Use /room 1 to create or join."
	}
	type entry struct {
		slot int
		chat.Conversation
	}
	var rows []entry
	var locked []int
	for _, slot := range slots {
		var r *chat.Room
		if active != nil && slot == max(1, active.slot) {
			r = active.room
		} else if owner != nil && owner.roomAccess[slot] {
			r = owner.rooms[slot]
		}
		if r == nil {
			locked = append(locked, slot)
			continue
		}
		summary, err := r.Summary()
		if err != nil {
			return "Cannot read room summary. Check storage and permissions."
		}
		rows = append(rows, entry{slot, summary})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Pinned != rows[j].Pinned {
			return rows[i].Pinned
		}
		return rows[i].Updated > rows[j].Updated
	})
	var out strings.Builder
	out.WriteString("Saved rooms · /room N to open")
	for _, row := range rows {
		fmt.Fprintf(&out, "\n[%d] %s", row.slot, row.Name)
		if row.Pinned {
			out.WriteString(" · pinned")
		}
		if row.Muted {
			out.WriteString(" · muted")
		}
		fmt.Fprintf(&out, " · %d unread", row.Unread)
		if row.Updated != 0 {
			out.WriteString(" · " + time.UnixMilli(row.Updated).Format("01-02 15:04"))
		}
		if row.Preview != "" {
			out.WriteString(" · " + row.Preview)
		}
	}
	if len(locked) > 0 {
		fmt.Fprintf(&out, "\nUnlock to preview %v", locked)
	}
	return out.String()
}

// Place the first unread at the bottom of the history window, even if the
// previous restore filter hid that page. Actual rendering controls receipts.
func (u *roomUI) jumpUnread() {
	summary, err := u.room.Summary()
	u.editor.overlay = ""
	u.note = ""
	if err != nil {
		u.note = "Cannot read room history. Check storage."
		return
	}
	if summary.FirstUnread == 0 {
		u.note = "No unread messages."
		return
	}
	u.end = summary.FirstUnread
	u.first = min(u.first, u.end-1)
	u.offset = 0
	u.refresh()
}

// The launcher owns one room at a time. Close the old worker set before
// creating a fresh editor, even when the next passphrase is cancelled.
func (a *launcher) openSlot(slot int) tea.Cmd {
	exists, err := chat.RoomExists(a.dir, slot)
	if err != nil {
		if a.child != nil {
			a.child.note = "Cannot list rooms. Check storage and permissions."
			return nil
		}
		a.notice = "Cannot list rooms. Check storage and permissions."
		a.prompt = true
		return nil
	}
	if a.closeRoom() != nil {
		a.notice = "Could not close room. Check your disk."
		a.prompt = true
		return a.Init()
	}
	a.prompt = false
	a.child = &roomUI{
		owner: a.owner, dir: a.dir, slot: slot, fresh: !exists, private: a.background,
		editor: model{console: &console{idle: a.idle, alerts: a.alerts, extensions: a.extensions, hosted: a.hosted, name: a.companion, plain: a.plain},
			width: max(1, a.width), height: max(1, a.height)},
	}
	return a.child.Init()
}

func (u *roomUI) parked(slot int) *chat.Room {
	if u.owner != nil {
		return u.owner.rooms[slot]
	}
	return nil
}
