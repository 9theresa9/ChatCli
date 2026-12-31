package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
	"strconv"
	"strings"
)

const (
	sky     = 81
	iris    = 111
	muted   = 146
	divider = 60
)

// Each miniature has a different face and a matching antenna silhouette.
var faces = []string{"[o^o]", "{v.v}", "<u_u>", "(=w=)", "[+.+]", "{*o*}", "<^v^>", "(o_O)", "[x-x]", "{~w~}"}
var inks = []int{81, 203, 84, 221, 141, 215, 39, 213, 154, 111}
var antenna = []string{
	"     ▄▀▀▄   ", "  ▀▄    ▄▀  ", "   ▄▀  ▀▄   ", "  ▄▄    ▄▄  ", "    ▄█▄     ",
	"  ▀▀▄  ▄▀▀  ", "    ▄▀▄▀    ", "  ▄▀    ▀▄  ", "   ▀█  █▀   ", "     ▄▄▀▀   ",
}

func paint(plain bool, ink int, s string) string {
	if plain {
		return s
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m", ink, s)
}
func mini(plain bool, i int) string { return paint(plain, inks[i-1], faces[i-1]) }
func mascot(plain bool, i int) []string {
	if plain {
		return []string{"     .--o   ", "   .------. ", "  |  " + faces[i-1] + " |", "   '------' ", "    /    \\  "}
	}
	c := inks[i-1]
	eyes := faces[i-1][1:4]
	return []string{
		paint(false, c, antenna[i-1]),
		paint(false, c, "  ▄██████▄  "),
		paint(false, c, " ██▌") + paint(false, 231, " "+eyes+" ") + paint(false, c, "▐██"),
		paint(false, c, "  ▀██████▀  "),
		paint(false, c, "   ▀▀  ▀▀   "),
	}
}
func rule(plain bool, w int) string {
	mark := "─"
	if plain {
		mark = "-"
	}
	return paint(plain, divider, strings.Repeat(mark, max(0, w-1)))
}
func bounded(lines []string, w int) string {
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(1, w-1), "")
	}
	return strings.Join(lines, "\n")
}
func (l *launch) View() tea.View {
	w, h := l.width, l.height
	if w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	lines := make([]string, h)
	idx := max(1, l.avatar)
	put := func(row int, text string) {
		if row >= 0 && row < h-2 {
			lines[row] = text
		}
	}
	tint := func(c int, s string) string { return paint(l.plain, c, s) }
	prompt := "选择 > "
	switch {
	case l.options != nil:
		put(0, "  "+tint(sky, "选择 Wi-Fi 网卡")+"    Esc 返回")
		put(1, "  局域网将可见设备 ID、颜色和端口。")
		put(2, "  确认网卡名称，避免误选 VPN。")
		for i, a := range l.options {
			name := a.Interface.Name
			if !textsafe.Printable(name, 80) {
				name = fmt.Sprintf("网卡 #%d", a.Interface.Index)
			}
			put(4+i, fmt.Sprintf("  %s   %s   %s", tint(sky, strconv.Itoa(i+1)), a.IP, name))
		}
		if len(l.options) == 0 {
			put(4, "  没有可用网卡，请检查 Wi-Fi。")
		}
	case l.picking:
		put(0, "  "+tint(sky, "选一个伙伴")+"    Esc 返回")
		for i := 1; i <= 10; i++ {
			row := 2 + (i-1)%5
			col := fmt.Sprintf("  %2d  %s    ", i, mini(l.plain, i))
			if row < h-3 {
				put(row, lines[row]+col)
			}
		}
		put(h-4, "  输入 1 到 10，按回车确认")
	default:
		return l.welcome(w, h, idx)
	}
	if l.notice != "" {
		put(h-3, "  "+l.notice)
	} else if l.plain && h >= 17 && w >= 50 {
		put(h-3, "  无色模式    可用 -color always 开启颜色")
	}
	if h > 1 {
		lines[h-2] = rule(l.plain, w)
	}
	lines[h-1] = "  " + tint(sky, prompt) + l.digits
	return screen(bounded(lines, w), true)
}

var companionNames = []string{"小澜", "小莓", "青芽", "星芒", "小堇", "橘子", "蓝鲸", "桃子", "青柠", "暮云"}

func (l *launch) welcome(w, h, i int) tea.View {
	m := l.editor
	m.console = &console{plain: l.plain}
	m.width, m.height = w, h
	tint := func(c int, s string) string { return paint(l.plain, c, s) }
	name := tint(inks[i-1], companionNames[i-1])
	title := tint(sky, "ChatCli")
	status := "未连接"
	head := "  " + mini(l.plain, i) + "  " + title + "  " + name + "  " + tint(muted, status)
	var rows []string
	if w >= 39 && h >= 14 {
		head = ""
		logo := mascot(l.plain, i)
		for n, part := range logo {
			line := "  " + part
			switch n {
			case 1:
				line += "    " + title
			case 2:
				line += "    " + name + "   " + tint(muted, status)
			case 3:
				line += "    " + tint(muted, "同一 Wi-Fi 聊天")
			}
			rows = append(rows, line)
		}
	}
	if l.help {
		rows = append(rows, "", "  /wifi 私聊    /room 群聊", "  /local 本机试聊    /avatar 换玩偶", "  /advanced 高级模式    /quit 退出")
	}
	if l.notice != "" {
		rows = append(rows, "", "  "+l.notice)
	}
	footer := "本机待命"
	if l.plain {
		footer += "   无色模式"
	}
	if l.help {
		footer = "Esc 返回"
	}
	return m.commandView(head, rows, homeActions, footer)
}
