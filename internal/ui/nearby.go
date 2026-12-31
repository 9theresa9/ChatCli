package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	"strconv"
	"strings"
	"time"
)

type step int

const (
	browse step = iota
	verify
	waiting
	chatting
	ended
	remove
)

type guidedUI struct {
	returnToList       bool
	stage              step
	devices            []network.Candidate
	selected           network.Candidate
	note               string
	deadline, nextDial time.Time
}
type refresh time.Time

func pulse() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(t time.Time) tea.Msg { return refresh(t) })
}

func (m *model) scan(now time.Time) {
	g := m.easy
	if g.stage == chatting || g.stage == ended {
		return
	}
	if s := m.Current(); s != nil {
		g.stage = chatting
		if m.Persistent() {
			m.contactPage = contactThread
		}
		g.selected.ID, g.selected.Color = s.ID, s.Color
		m.blink = false

		m.input = nil
		m.add(paint(m.plain, muted, "  Press Enter to send"))
		return
	}
	var failed bool
	g.devices, failed = m.Nearby(now)
	if failed {
		g.note = "Discovery unavailable. Check your network. Esc to go back."
	}
	if g.stage == browse {
		return
	}
	if !now.Before(g.deadline) {
		m.resetSelection("Pairing timed out. Check the network and try again.")
		return
	}
	if g.stage != waiting {
		return
	}
	if !now.Before(g.nextDial) {
		m.TryPair(now)
		g.nextDial = now.Add(4 * time.Second)
	}
}

func (m *model) resetSelection(note string) {
	g := m.easy
	if !m.CancelPair() {
		g.stage = ended
		return
	}
	g.stage = browse
	g.note = note
	g.selected = network.Candidate{}
	m.input = nil
}

func (m *model) choose(k tea.KeyPressMsg, now time.Time) tea.Cmd {
	g := m.easy
	if k.Code == tea.KeyEsc {
		if g.stage == remove {
			g.stage = verify
			return nil
		}
		if g.stage == browse && g.returnToList {
			g.stage = chatting
			g.returnToList = false
			m.clearDraft()
			m.showContacts()
			return nil
		}
		if g.stage == browse || g.stage == ended {
			m.back = true
			return tea.Quit
		}
		m.resetSelection("Canceled")
		return nil
	}

	if g.stage == ended {
		return nil
	}
	if g.stage == browse {
		if m.Persistent() && strings.EqualFold(k.String(), "c") {
			g.stage = chatting
			m.clearDraft()
			m.fromBrowse = !g.returnToList
			g.returnToList = false
			m.showContacts()
			return nil
		}
		switch k.Code {
		default:
			for _, r := range k.Text {
				if r >= '0' && r <= '9' && len(m.input) < 2 {
					m.input = append(m.input, r)
				}
			}
		case tea.KeyBackspace:
			if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
			}
		case tea.KeyEnter:
			i, _ := strconv.Atoi(string(m.input))
			m.input = nil
			if i < 1 || i > len(g.devices) || !g.devices[i-1].Valid(now) {
				g.note = "Choose a device from the list"
				return nil
			}
			g.selected = g.devices[i-1]
			if m.Persistent() && m.SelectPeer(g.selected.ID) {
				m.contactPage = contactThread
				g.stage = chatting
				m.refreshInbox()
				return nil
			}
			g.stage = verify
			g.note = ""
			g.deadline = now.Add(time.Minute)
		}
		return nil
	}
	if !now.Before(g.deadline) {
		m.resetSelection("Timed out. Choose again.")
		return nil
	}
	switch strings.ToLower(k.String()) {
	case "n":
		m.resetSelection("Declined. No connection made.")
	case "f":
		if _, ok := m.Snapshot().Friends[g.selected.ID]; ok && g.stage == verify {
			g.stage = remove
		}
	case "y":
		if m.width < 40 || m.height < 17 {
			return nil
		}
		if g.stage == remove {
			if m.Forget(g.selected.ID) == "Removed" {
				m.resetSelection("Friend removed")
			} else {
				m.resetSelection("Could not remove friend. Check folder permissions.")
			}
			return nil
		}

		if g.stage != verify {
			return nil
		}
		// Refresh only the exact pinned identity and endpoint, never a list index.
		for _, d := range g.devices {
			if d.ID == g.selected.ID && d.Addr == g.selected.Addr && d.Valid(now) {
				if !m.Authorize(d, now) {
					m.resetSelection("Device busy or friends list full")
					return nil
				}
				g.stage = waiting
				g.deadline = now.Add(time.Minute)
				g.nextDial = now
				return nil
			}
		}
		m.resetSelection("Device moved or left. Verify again.")
	}
	return nil
}

func (m *model) panel() string {
	g := m.easy
	id := m.Self()
	netLabel := "Same Wi-Fi"
	if !m.LAN() {
		netLabel = "Local test"
	}
	var b strings.Builder
	if m.width >= 64 {
		fmt.Fprintf(&b, "\n  ChatCli    %s    You are %s %s\n\n", netLabel, m.doll(m.Snapshot().Color), chat.Nickname(id))
	} else {
		fmt.Fprintf(&b, "  You are %s %s\n\n", m.doll(m.Snapshot().Color), chat.Nickname(id))
	}
	switch g.stage {
	case browse:
		if m.Persistent() {
			b.WriteString("  C  " + inboxStatus(m.Client) + "\n")
		}
		b.WriteString("  Esc Back   Both people choose a device number and press Enter.\n\n")
		if len(g.devices) == 0 {
			if m.LAN() {
				b.WriteString("  Looking for people on this Wi-Fi network...\n  Guest networks and client isolation can block discovery.\n")
			} else {
				b.WriteString("  Open ChatCli in a second window and type /local.\n")
			}
		}
		p := m.Snapshot()
		for i, d := range g.devices {
			state := "Unverified"
			if _, ok := p.Friends[d.ID]; ok {
				state = "Saved / verify again"
				if m.Persistent() {
					state = "Saved"
				}
			}
			fmt.Fprintf(&b, "  %2d    %s  %s    %s\n", i+1, m.doll(d.Color), chat.Nickname(d.ID), state)
		}
		fmt.Fprintf(&b, "\n  %s\n  Device > %s", g.note, string(m.input))
	case verify, waiting, remove:
		if m.width < 40 || m.height < 17 {
			return "Esc Back   Resize to 40 x 17 to verify."
		}
		fmt.Fprintf(&b, "  Esc Cancel\n  Your fingerprint    %s\n%s\n\n  Their fingerprint    %s\n%s\n\n", chat.Nickname(id), chat.Fingerprint(id), chat.Nickname(g.selected.ID), chat.Fingerprint(g.selected.ID))
		if g.stage == waiting {
			b.WriteString("  Waiting for confirmation... N Cancel\n  Pairing expires in one minute.")
		} else if g.stage == remove {
			b.WriteString("  Remove friend?   Y Remove   N Cancel")
		} else {
			b.WriteString("  Cross-check both full fingerprints.\n  Names and colors can be copied.\n\n  Y Trust and connect   N Decline")
			if _, ok := m.Snapshot().Friends[g.selected.ID]; ok {
				b.WriteString("    F Remove")
			}
		}
	case ended:
		b.WriteString("  Chat ended. Esc Back")
	}
	return b.String()
}
