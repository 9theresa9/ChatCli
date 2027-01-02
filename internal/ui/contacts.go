package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
)

// Keep the visible row order stable while incoming messages change recency.
// Enter resolves the exact ID on that row, never a refreshed numeric position.
func (m *model) updateContacts() {
	fresh := m.Chats()
	for i, p := range m.list {
		for _, c := range fresh {
			if c.ID == p.ID {
				m.list[i] = c
				break
			}
		}
	}
}

func (m *model) contactsKey(k tea.KeyPressMsg) bool {
	if k.Code == tea.KeyF2 && !m.LAN() && len(m.input) == 0 && !m.overflow {
		m.openWiFi()
		return true
	}
	if m.contactPage != contactList {
		return false
	}
	if len(m.input) > 0 || m.overflow {
		if k.Code == tea.KeyEnter {
			if _, open := m.matches(m.actions()); !open || m.overflow {
				m.clearDraft()
				m.overlay = "Choose a contact before typing a message."
				return true
			}
		}
		return false
	}
	n := len(m.list) + 1
	switch k.Code {
	case tea.KeyUp:
		m.contactIndex = (m.contactIndex + n - 1) % n
	case tea.KeyDown:
		m.contactIndex = (m.contactIndex + 1) % n
	case tea.KeyEnter:
		if m.overlay != "" {
			m.overlay = ""
			return true
		}
		if m.contactIndex == len(m.list) {
			m.openWiFi()
			return true
		}
		peer := m.list[m.contactIndex]
		if !m.SelectPeer(peer.ID) {
			m.showContacts()
			m.overlay = "Contact unavailable. Pair again."
			return true
		}
		m.contactPage = contactThread
		m.history = nil
		m.refreshInbox()
	default:
		return false
	}
	return true
}

func (m *model) openWiFi() {
	if m.WiFiPaused() {
		m.overlay = "Wi-Fi paused. /home then /lock to reset."
		return
	}
	if m.LAN() {
		if m.contactPage == contactList {
			m.contactPage = noContacts
			m.easy.returnToList = true
			m.easy.stage = browse
			m.easy.devices = nil
			m.easy.note = ""
			m.history = nil
			m.overlay = ""
			m.fromBrowse = false
		} else {
			m.overlay = "Wi-Fi is on. Open /chats to pair another device."
		}
		return
	}
	m.picker = &launch{plain: m.plain, prompt: true}
	m.picker.route("/wifi")
}

func (m *model) adapterKey(k tea.KeyPressMsg) {
	p := m.picker
	if k.Code == tea.KeyEsc {
		m.picker = nil
		return
	}
	p.Update(k)
	if p.choice != 1 {
		return
	}
	p.choice = 0
	if err := m.EnableWiFi(p.selected); err != nil {
		p.notice = err.Error()
		return
	}
	m.picker = nil
	if m.contactPage == contactList && len(m.list) == 0 {
		m.openWiFi()
	}
}

func contactName(p chat.Conversation) string {
	name := p.Name
	if p.Muted {
		name = "[mute] " + name
	}
	if p.Pinned {
		name = "[pin] " + name
	}
	return name
}
func (m *model) contactsView() tea.View {
	title, action := "Saved contacts  |  Wi-Fi off", "Enable Wi-Fi / pair device"
	if m.WiFiPaused() {
		title, action = "Saved contacts  |  Wi-Fi paused", "Use /home then /lock to reset"
	} else if m.LAN() {
		title, action = "Saved contacts  |  Wi-Fi on", "Pair a new device"
	}
	if m.idle != nil && m.idle.language == "zh" {
		title, action = "联系人   无线网络关闭", "启用无线网络 / 配对设备"
		if m.WiFiPaused() {
			title, action = "联系人   无线网络已暂停", "先 /home 再 /lock 重置"
		} else if m.LAN() {
			title, action = "联系人   无线网络已启用", "配对新设备"
		}
	}
	rows := []string{}
	if len(m.list) == 0 {
		rows = append(rows, m.idle.tr("No paired contacts.", "暂无已配对联系人。"))
	}
	width := max(1, m.width-1)
	visible := max(1, m.height-6-len(rows))
	start := max(0, m.contactIndex-visible+1)
	for i := start; i <= len(m.list) && i < start+visible; i++ {
		label := action
		if i < len(m.list) {
			p := m.list[i]
			state := m.idle.tr("offline", "离线")
			if p.Online {
				state = m.idle.tr("online", "在线")
			}
			if p.Unread > 0 {
				state += fmt.Sprintf(" +%d", p.Unread)
			}
			if p.Invitation {
				state += " file"
			}
			detail := " #" + suffix(p.ID) + "  " + state
			if p.Updated > 0 {
				detail += "  " + time.UnixMilli(p.Updated).Format("01-02 15:04")
			}
			label = ansi.Truncate(contactName(p), max(3, width-2-len(detail)), "...") + detail + "  " + p.Preview
		}
		label = ansi.Truncate(label, max(1, width-2), "")
		if i == m.contactIndex {
			label = paint(m.plain, sky, "> "+label)
		} else {
			label = "  " + label
		}
		rows = append(rows, label)
	}
	if m.overlay != "" {
		rows = append(rows, strings.Split(ansi.Hardwrap(m.overlay, width, true), "\n")...)
	}
	hint := m.idle.tr("Up/Dn  Enter open  Esc Back", "↑↓ 选择   Enter 打开   Esc 返回")
	if width >= 62 && !m.LAN() {
		hint += "   F2 Enable Wi-Fi for delivery"
	}
	return m.commandView(title, rows, m.actions(), hint)
}
