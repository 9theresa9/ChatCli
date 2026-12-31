package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/9theresa9/ChatCli/internal/network"

	"strconv"
	"strings"
)

type launch struct {
	editor               model
	prompt               bool
	mode                 int
	dir, companion       string
	renaming             bool
	help                 bool
	back, plain, picking bool
	width, height        int
	look, preview        appearance
	choice               int
	options              []network.Adapter
	selected             network.Adapter
	digits, notice       string
}

func (l *launch) Init() tea.Cmd { return nil }
func (l *launch) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		l.width, l.height = size.Width, size.Height
		return l, nil
	}
	home := l.options == nil && !l.picking
	if paste, ok := msg.(tea.PasteMsg); ok && home {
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
			if len(m.input) > 0 || l.help || l.notice != "" {
				m.clearDraft()
				l.help = false
				l.notice = ""
				return l, nil
			}
			return l, tea.Quit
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
	if value, ok := strings.CutPrefix(name, "/name "); ok {
		l.rename(value)
		return l, nil
	}
	switch name {
	case "/name":
		l.renaming = true
	case "/wifi", "1":
		items, err := network.Adapters(true)
		l.options = append([]network.Adapter{}, items...)
		if err != nil {
			l.notice = "Some adapters could not be listed. Check network settings."
		}
	case "/local", "2":
		l.choice = 2
	case "/advanced", "3":
		l.choice = 3
	case "/room", "4":
		l.choice = 4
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
