package ui

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	tea "github.com/charmbracelet/bubbletea"
	"strconv"
	"strings"
)

type launch struct {
	back           bool
	choice         int
	options        []network.Adapter
	selected       network.Adapter
	digits, notice string
}

func (l *launch) Init() tea.Cmd { return nil }
func (l *launch) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return l, nil
	}
	switch k.Type {
	case tea.KeyCtrlC, tea.KeyCtrlD:
		l.choice = 0
		return l, tea.Quit
	case tea.KeyEsc:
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
	case tea.KeyRunes:
		if k.Paste {
			return l, nil
		}
		for _, r := range k.Runes {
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
		case 2, 3:
			l.choice = i
			return l, tea.Quit
		default:
			l.notice = "请输入 1、2 或 3，按回车继续"
		}
	}
	return l, nil
}

func (l *launch) View() string {
	var b strings.Builder
	b.WriteString("\n  [o^o]   ChatCli     选编号后按回车\n\n")
	if l.options == nil {
		b.WriteString("  1   同一 Wi-Fi 聊天     两台电脑各选一次\n\n  2   本机模拟            在两个窗口都选 2\n\n  3   高级模式            手动连接、管理好友与颜色\n\n  默认未联网   Esc 退出\n")
	} else {
		b.WriteString("  选择本机 Wi-Fi 网卡   Esc 返回\n  开启后会在此局域网发送公开设备 ID、颜色和端口。\n  请确认网卡名称，勿误选 VPN 或虚拟网卡。\n\n")
		for i, a := range l.options {
			name := a.Interface.Name
			if !textsafe.Printable(name, 80) {
				name = fmt.Sprintf("网卡 #%d", a.Interface.Index)
			}
			fmt.Fprintf(&b, "  %d   %s   %s\n", i+1, name, a.IP)
		}
		if len(l.options) == 0 {
			b.WriteString("  未找到可用私网网卡，请检查 Wi-Fi。可返回选 3 手动连接。\n")
		}
	}
	fmt.Fprintf(&b, "\n  %s\n  > %s_", l.notice, l.digits)
	return b.String()
}
