package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/network"
)

const adapterWarning = "Some adapters could not be listed. Check network settings."

type launch struct {
	destinations         []destination
	selectedRow          int
	target               string
	idle                 *idleLock
	alerts               *alerts
	extensions           *extension.Registry
	owner                *Session
	hosted               bool
	pass                 []byte
	background           *chat.Client
	editor               model
	prompt               bool
	mode                 int
	dir, companion       string
	renaming             bool
	help                 bool
	back, plain, picking bool
	width, height        int
	look, preview        appearance
	choice, slot         int
	options              []network.Adapter
	selected             network.Adapter
	digits, notice       string
}

func (l *launch) Init() tea.Cmd {
	if l.background != nil {
		return pulse()
	}
	return nil
}
func (l *launch) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(refresh); ok {
		return l, l.Init()
	}
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		l.width, l.height = size.Width, size.Height
		return l, nil
	}
	home := l.options == nil && !l.picking
	if paste, ok := msg.(tea.PasteMsg); ok && home && l.destinations == nil {
		l.prompt = true
		l.editor.insert(paste.Content)
		return l, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return l, nil
	}
	if k.String() == "ctrl+c" || k.String() == "ctrl+d" {
		return l, tea.Quit
	}
	if len(l.destinations) > 0 {
		return l.inboxKey(k)
	}
	if home && !l.renaming && len(l.editor.input) == 0 && k.Code == tea.KeyF4 {
		return l.route("/inbox")
	}
	if l.picking {
		l.avatarKey(k)
		return l, nil
	}
	if l.renaming {
		l.nameKey(k)
		return l, nil
	}
	if home {
		m := &l.editor
		if !l.prompt {
			switch k.Code {
			case tea.KeyUp:
				l.mode = (l.mode + len(modes) - 1) % len(modes)
			case tea.KeyDown:
				l.mode = (l.mode + 1) % len(modes)
			case tea.KeyEnter:
				return l.route(modes[l.mode].command)
			case tea.KeyEsc:
				l.prompt = true
			default:
				if k.Text == "" {
					return l, nil
				}
				l.prompt = true
			}
			if k.Text == "" {
				return l, nil
			}
		}
		if name, handled := m.slash(k, homeActions); handled {
			if name != "" {
				return l.route(name)
			}
			return l, nil
		}
		if len(m.input) == 0 && strings.EqualFold(k.Text, "c") {
			return l.route("/avatar")
		}
		switch k.Code {
		case tea.KeyEsc:
			if len(m.input) > 0 || m.overflow {
				m.clearDraft()
				return l, nil
			}
			if l.help || l.notice != "" {
				m.clearDraft()
				l.help = false
				l.notice = ""
				return l, nil
			}
			l.prompt = false
			return l, nil
		case tea.KeyEnter:
			if len(m.input) == 0 && !m.overflow {
				l.help = false
				l.notice = ""
				l.prompt = false
				return l, nil
			}
			line := string(m.input)
			if m.overflow {
				line = ""
			}
			m.clearDraft()
			return l.route(line)
		default:
			m.edit(k)
			return l, nil
		}
	}
	switch k.Code {
	case tea.KeyEsc:

		l.options = nil
		l.digits = ""
		l.notice = ""
	case tea.KeyDown, tea.KeyUp:
		if len(l.options) > 0 {
			i, _ := strconv.Atoi(l.digits)
			if k.Code == tea.KeyDown {
				i = i%len(l.options) + 1
			} else if i <= 1 {
				i = len(l.options)
			} else {
				i--
			}
			l.digits = strconv.Itoa(i)
		}
	case tea.KeyBackspace:
		if len(l.digits) > 0 {
			l.digits = l.digits[:len(l.digits)-1]
		}
	default:

		for _, r := range k.Text {
			if r >= '0' && r <= '9' && len(l.digits) < 3 {
				l.digits += string(r)
			}
		}
	case tea.KeyEnter:
		i, _ := strconv.Atoi(l.digits)
		l.digits = ""
		l.notice = ""

		if l.options != nil {
			if i < 1 || i > len(l.options) {
				l.notice = "Enter an adapter number"
				return l, nil
			}
			l.choice = 1
			l.selected = l.options[i-1]
			return l, tea.Quit
		}
	}
	return l, nil
}

func (l *launch) route(name string) (tea.Model, tea.Cmd) {
	l.prompt = true
	l.notice = ""
	l.help = false
	if result, ok := l.idle.command(name); ok {
		l.notice = result
		return l, nil
	}
	if result, ok := l.alerts.command(name); ok {
		l.notice = result
		return l, nil
	}
	if value, ok := strings.CutPrefix(name, "/name "); ok {
		l.rename(value)
		return l, nil
	}
	if name == "/search" || strings.HasPrefix(name, "/search ") || name == "/reply" || strings.HasPrefix(name, "/reply ") {
		l.notice = "Open a saved chat or room first."
		return l, nil
	}
	if strings.HasPrefix(name, "/room ") {
		slot, ok := roomNumber(name)
		if !ok {
			l.notice = roomHelp
			return l, nil
		}
		l.slot, l.choice = slot, 4
		return l, tea.Quit
	}
	switch name {
	case "/inbox", "/drafts":
		l.inbox(name == "/drafts")
	case "/rooms":
		l.notice = roomList(l.dir, l.owner, nil)
	case "/chats", "/contacts":
		l.choice = 5
	case "/lock":
		err := l.owner.closeRooms()
		if l.background != nil {
			if e := l.background.Shutdown(); e != nil {
				err = e
			}
		}
		l.finishLock(err)
	case "/name":
		l.renaming = true
	case "/wifi", "1":
		if l.background != nil && l.background.LAN() {
			l.choice = 1
			break
		}
		items, err := network.Adapters(true)
		l.options = append([]network.Adapter{}, items...)
		if err != nil {
			l.notice = adapterWarning
		}
	case "/local", "2":
		l.choice = 2
	case "/advanced", "3":
		l.choice = 3
	case "/room", "4":
		l.choice, l.slot = 4, 1
	case "/avatar":
		l.preview = l.look
		l.picking = true
	case "/help":
		l.help = true
	case "/quit", "/exit":
		return l, tea.Quit
	default:
		l.notice = "Type / to choose a command"
	}
	if l.choice != 0 {
		return l, tea.Quit
	}
	return l, nil
}

func (l *launch) finishLock(err error) {
	l.background = nil
	l.companion = loadName(l.dir)
	l.owner.set(nil)
	l.notice = "Private history locked."
	if err != nil {
		l.notice = "Private history closed with a storage error. Check your disk."
	}
}

// Keep the terminal reader alive across home/room transitions. The launcher
// owns the child lifetime, including exits triggered by the terminal.
type launcher struct {
	alarm, expired bool
	resume         *chat.Client
	*launch
	child    *roomUI
	password *privatePrompt
}

func (a *launcher) closeRoom() error {
	if a.child == nil {
		return nil
	}
	u := a.child
	a.child = nil
	return u.close()
}
func (a *launcher) View() tea.View {
	if a.expired {
		return screen("Locked after inactivity.", false)
	}
	if a.password != nil {
		return a.password.view(a.launch)
	}
	if a.child != nil {
		if a.background != nil && a.child.page == talking {
			a.child.inbox = inboxStatus(a.background)
		}
		return a.child.View()
	}
	return a.launch.View()
}
func (a *launcher) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.expired || a.idle.event(msg) {
		a.expired = true
		a.choice = 0
		return a, tea.Quit
	}
	if _, ok := msg.(idleTick); ok {
		a.alarm = false
		return a, a.watchIdle(nil)
	}
	m, cmd := a.update(msg)
	return m, a.watchIdle(cmd)
}
func (a *launcher) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.password != nil {
		return a, a.passwordKey(msg)
	}
	if a.child != nil {
		if sz, ok := msg.(tea.WindowSizeMsg); ok {
			a.width = sz.Width
			a.height = sz.Height
		}
		_, cmd := a.child.Update(msg)
		if slot := a.child.switchTo; slot != 0 {
			a.child.switchTo = 0
			return a, a.openSlot(slot)
		}
		if a.child.back {
			if a.closeRoom() != nil {
				a.notice = "Could not close room. Check your disk."
				a.prompt = true
			}
			return a, a.Init()
		}
		return a, cmd
	}
	_, cmd := a.launch.Update(msg)
	if a.background != nil && !a.background.Guided() && (a.choice == 3 || a.choice == 5 || a.choice == 1) {
		a.choice = 3
		return a, tea.Quit
	}
	if a.choice == 3 || (a.choice == 1 || a.choice == 5) && a.background == nil {
		a.askPass(a.choice)
		return a, nil
	}
	if a.choice != 4 {
		return a, cmd
	}
	a.choice = 0
	return a, a.openSlot(a.slot)
}
