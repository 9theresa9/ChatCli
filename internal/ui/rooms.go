package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

const roomHelp = "/rooms lists saved slots. /room N opens or sets up slot 1-99. /leave locks this room."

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

func roomList(dir string) string {
	slots, err := chat.RoomSlots(dir)
	if err != nil {
		return "Cannot list rooms. Check storage and permissions."
	}
	if len(slots) == 0 {
		return "No saved rooms. Use /room 1 to create or join."
	}
	return fmt.Sprintf("Saved rooms %v. Use /room N to open or set up a slot.", slots)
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
		dir: a.dir, slot: slot, fresh: !exists, private: a.background,
		editor: model{console: &console{alerts: a.alerts, extensions: a.extensions, hosted: a.hosted, name: a.companion, plain: a.plain},
			width: max(1, a.width), height: max(1, a.height)},
	}
	return a.child.Init()
}
