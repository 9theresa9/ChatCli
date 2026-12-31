package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/9theresa9/ChatCli/internal/network"

	"strconv"
	"strings"
)

type launch struct {
	back, plain, picking  bool
	width, height, avatar int
	choice                int
	options               []network.Adapter
	selected              network.Adapter
	digits, notice        string
}

func (l *launch) Init() tea.Cmd { return nil }
func (l *launch) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		l.width, l.height = size.Width, size.Height
		return l, nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return l, nil
	}
	if k.String() == "ctrl+c" || k.String() == "ctrl+d" {
		return l, tea.Quit
	}
	if l.options == nil && strings.EqualFold(k.Text, "c") {
		l.picking = true
		l.notice = ""
		l.digits = ""
		return l, nil
	}
	switch k.Code {
	case tea.KeyEsc:
		if l.picking {
			l.picking = false
			l.notice = ""
			l.digits = ""
			return l, nil
		}
		if l.options == nil {
			l.choice = 0
			return l, tea.Quit
		}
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
		if l.picking {
			if i < 1 || i > 10 {
				l.notice = "请输入 1 到 10"
				return l, nil
			}
			l.avatar = i
			l.picking = false
			l.notice = "已选择。进入群聊、Wi-Fi 或高级模式时保存。"
			return l, nil
		}
		if l.options != nil {
			if i < 1 || i > len(l.options) {
				l.notice = "请选择列表中的网卡编号"
				return l, nil
			}
			l.choice = 1
			l.selected = l.options[i-1]
			return l, tea.Quit
		}
		switch i {
		case 1:
			items, err := network.Adapters(true)
			l.options = append([]network.Adapter{}, items...)
			if err != nil {
				l.notice = "系统未能列出全部网卡，请检查网络设置。"
			}
		case 2, 3, 4:
			l.choice = i
			return l, tea.Quit
		default:
			l.notice = "请输入 1 到 4，按回车继续"
		}
	}
	return l, nil
}
