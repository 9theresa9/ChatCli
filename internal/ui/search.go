package ui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
)

const searchHelp = "/search words from:name after:YYYY-MM-DD before:YYYY-MM-DD\nUse any filter. Dates or RFC3339 are inclusive. /search next continues. page:2 skips a 256-record window.\nscope:current or scope:private. In rooms also scope:rooms or scope:all."

func (u *console) startSearch(line string) (*chat.Search, error) {
	args := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "/search"))
	if args == "next" {
		if u.nextSearch == nil {
			return nil, errors.New("No next page. Start a new search.")
		}
		// Keep the cursor available if the user cancels a room prompt.
		next := *u.nextSearch
		return &next, nil
	}
	u.nextSearch = nil
	return chat.ParseSearch(args)
}

func (u *console) searchResults(q *chat.Search) string {
	u.nextSearch = q.Next()
	var lines []string
	for _, h := range q.Hits {
		at := "unknown time"
		if h.At > 0 {
			at = time.UnixMilli(h.At).Local().Format("2006-01-02 15:04")
		}
		lines = append(lines, fmt.Sprintf("%s #%d %s %s > %s", h.Conversation, h.Number, at, h.Sender, h.Text))
	}
	if len(lines) == 0 {
		lines = append(lines, "No matches on this page.")
	}
	if u.nextSearch != nil {
		lines = append(lines, "More: /search next")
	}
	return strings.Join(lines, "\n")
}

func (u *console) search(line string) string {
	if u.Client == nil || !u.Persistent() {
		return chat.ErrHistoryLocked.Error()
	}
	q, err := u.startSearch(line)
	if err != nil {
		return err.Error()
	}
	if q.Scope == "rooms" || q.Scope == "all" {
		return "Open /room from home to search encrypted rooms."
	}
	if err := u.Search(q); err != nil {
		return err.Error()
	}
	return u.searchResults(q)
}

type roomSearch struct {
	query     *chat.Search
	remaining []int
	skipped   int
}

func (u *roomUI) search(line string) {
	m := &u.editor
	m.overlay = ""
	u.note = ""
	q, err := m.startSearch(line)
	if err != nil {
		u.note = err.Error()
		return
	}
	if q.Scope == "all" || q.Scope == "private" {
		if u.private == nil {
			u.note = "Unlock private chats first, or use scope:rooms."
			return
		}
		if err := u.private.Search(q); err != nil {
			u.note = err.Error()
			return
		}
	}
	if q.Scope != "private" {
		if err := u.room.Search(q, max(1, u.slot)); err != nil {
			u.note = err.Error()
			return
		}
	}
	if q.Scope == "all" || q.Scope == "rooms" {
		slots, err := chat.RoomSlots(u.dir)
		if err != nil {
			u.note = "Cannot list room archives."
			return
		}
		prompt := &roomSearch{query: q}
		for _, slot := range slots {
			if slot != max(1, u.slot) && q.IncludesRoom(slot) {
				prompt.remaining = append(prompt.remaining, slot)
			}
		}
		if len(prompt.remaining) > 0 {
			u.searching = prompt
			u.page = searchUnlock
			return
		}
	}
	m.overlay = m.searchResults(q)
}

// Other slots are unlocked one at a time without discovery. The active
// room's editor never receives the password as a chat command.
func (u *roomUI) searchKey(k tea.KeyPressMsg) {
	m, p := &u.editor, u.searching
	switch k.Code {
	case tea.KeyEsc:
		u.reset()
		u.note = ""
		u.searching = nil
		u.page = talking
	case tea.KeyEnter:
		defer u.reset()
		if m.overflow {
			u.note = "Invalid passphrase."
			return
		}
		if len(m.input) == 0 {
			p.skipped++
		} else {
			pass := []byte(string(m.input))
			r := u.parked(p.remaining[0])
			temporary := r == nil
			var err error
			if temporary {
				r, err = chat.OpenRoomSlot(u.dir, p.remaining[0], pass, false, 0)
			} else if !r.Resume(pass) {
				err = chat.ErrHistoryLocked
			}
			clear(pass)
			if err != nil {
				u.note = "Cannot unlock. Retry or press Enter to skip."
				return
			}
			err = r.Search(p.query, p.remaining[0])
			var closeErr error
			if temporary {
				closeErr = r.Close()
			}
			if err != nil || closeErr != nil {
				u.note = "Cannot search or close room. Check storage."
				u.searching = nil
				u.page = talking
				return
			}
		}
		u.note = ""
		p.remaining = p.remaining[1:]
		if len(p.remaining) == 0 {
			m.overlay = m.searchResults(p.query)
			if p.skipped > 0 {
				m.overlay += fmt.Sprintf("\nSkipped %d locked room(s).", p.skipped)
			}
			u.searching = nil
			u.page = talking
		}
	default:
		m.edit(k)
	}
}
