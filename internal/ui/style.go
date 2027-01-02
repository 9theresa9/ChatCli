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
var inks = []int{81, 203, 122, 221, 141, 215, 39, 213, 154, 111}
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
	if len(l.destinations) > 0 {
		return l.dashboard(w, h)
	}
	lines := make([]string, h)
	idx := l.look.tint()
	put := func(row int, text string) {
		if row >= 0 && row < h-2 {
			lines[row] = text
		}
	}
	tint := func(c int, s string) string { return paint(l.plain, c, s) }
	prompt := "Choose > "
	switch {
	case l.options != nil:
		put(0, "  "+tint(sky, "Choose Wi-Fi adapter")+" Esc Back")
		put(1, "  Your device ID, color and port will be visible on the LAN.")
		put(2, "  Up/Down or number, then Enter. Check for VPNs.")
		for i, a := range l.options {
			name := a.Interface.Name
			if !textsafe.Printable(name, 80) {
				name = fmt.Sprintf("Adapter #%d", a.Interface.Index)
			}
			put(4+i, fmt.Sprintf("  %s   %s   %s", tint(sky, strconv.Itoa(i+1)), a.IP, name))
		}
		if len(l.options) == 0 {
			put(4, "  No adapters found. Check Wi-Fi.")
		}
	case l.picking:
		return l.avatarView(w, h)
	default:
		return l.welcome(w, h, idx)
	}
	if l.notice != "" {
		put(h-3, "  "+l.notice)
	} else if l.plain && h >= 17 && w >= 50 {
		put(h-3, "  Plain mode   Use -color always for color")
	}
	if h > 1 {
		lines[h-2] = rule(l.plain, w)
	}
	lines[h-1] = "  " + tint(sky, prompt) + l.digits
	return screen(bounded(lines, w), true)
}

var companionNames = []string{"Ripple", "Berry", "Sprout", "Spark", "Violet", "Mango", "Blue", "Peach", "Lime", "Dusk"}

func (l *launch) welcome(w, h, i int) tea.View {
	m := l.editor
	m.console = &console{plain: l.plain, idle: l.idle}
	m.width, m.height = w, h
	tint := func(c int, s string) string { return paint(l.plain, c, s) }
	if l.renaming {
		rows := []string{"  Use 1-24 characters.", "  Visible to chat recipients.", "  Enter Save   Esc Cancel"}
		if l.notice != "" {
			rows = append(rows, "  "+l.notice)
		}
		return compose(&m, "  Rename your companion", rows, "  Name > ")
	}
	display := l.companion
	if display == "" {
		display = companionNames[i-1]
	}
	if !l.prompt && l.notice == "" {
		return l.modeView(w, h, i, display)
	}
	name := tint(inks[i-1], ansi.Truncate(display, max(2, w-19), "..."))
	title := tint(sky, "ChatCli")
	status := l.idle.tr("Offline", "离线")
	if l.background != nil {
		status = l.idle.tr("Unlocked", "已解锁")
	}
	head := "  " + l.look.face(l.plain) + "  " + title + "  " + name
	if ansi.StringWidth(head)+len(status)+2 < w {
		head += "  " + tint(muted, status)
	}
	var rows []string
	available := h - 6
	if l.help {
		available -= 6
	}
	if l.notice != "" {
		available -= 2
	}
	if matches, open := m.matches(homeActions); open {
		available -= max(1, len(matches))
	}
	if w >= 48 && available >= 7 {
		head = ""
		logo := l.look.portrait(l.plain, w-28, available)
		margin := max(0, (len(logo)-7)/2)
		name = tint(l.look.ink(), ansi.Truncate(display, max(2, w-ansi.StringWidth(logo[0])-21), "..."))
		for n, part := range logo {
			line := "  " + part
			switch n - margin {
			case 1:
				line += "    " + title
			case 2:
				line += "    " + name + "   " + tint(muted, status)
			case 3:
				line += "    " + tint(muted, l.idle.tr("Chat over Wi-Fi", "局域网加密聊天"))
			}
			rows = append(rows, line)
		}
	}
	if l.help && l.idle != nil && l.idle.language == "zh" {
		rows = append(rows, "/chats 私聊 · /rooms 群列表 · /room N 打开群", "/inbox 全部会话 · /drafts 草稿 · /lang en 切换英文", "/settings 设置 · /notify 通知 · /autolock 自动锁定", "/name 昵称 · /avatar 头像 · /quit 退出")
	} else if l.help {
		rows = append(rows, "/inbox · /drafts · /lang zh · /settings", "  /wifi Private chat    /rooms List   /room N Open or create", "  /local Local test     /avatar Change avatar", "  /name Rename your companion", "  "+notifyHelp, "  /advanced Tools       /quit Quit")
	}
	if l.notice != "" {
		rows = append(rows, "")
		rows = append(rows, strings.Split(ansi.Hardwrap("  "+l.notice, max(1, w-1), true), "\n")...)
	}
	footer := l.idle.tr("Esc Back   Enter  Chat options   F4 Inbox", "Esc 返回   Enter 选择聊天   F4 全部会话")
	if l.background != nil {
		footer = "Esc Back   " + inboxStatus(l.background) + "   /lock"
	}
	if l.plain {
		if w < 35 && l.background == nil {
			footer = "Esc Back   Enter Options"
		} else {
			footer += "   Plain mode"
		}
	}
	if l.help {
		footer = "Esc Back"
	}
	return m.commandView(head, rows, homeActions, footer)
}
