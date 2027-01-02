package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type chatMode struct {
	label, command       string
	description, compact [2]string
}

var modes = []chatMode{
	{"Private chat", "/chats",
		[2]string{"Open saved chats, even when friends are offline.", "Enable Wi-Fi to deliver messages or pair a new device."},
		[2]string{"Message offline friends.", "Wi-Fi for delivery or pairing."}},
	{"Group room", "/room",
		[2]string{"Group rooms keep encrypted chat history on this device.", "Unlock your room with your passphrase."},
		[2]string{"Encrypted local history.", "Unlock with a passphrase."}},
	{"Local test", "/local",
		[2]string{"Open two windows on this computer to try a private chat.", "Temporary session. No history or Wi-Fi needed."},
		[2]string{"Open two windows on this PC.", "Temporary. No history."}},
}

func (l *launch) modeView(w, h, i int, display string) tea.View {
	lines := make([]string, h)
	put := func(y int, s string) {
		if y >= 0 && y < h {
			lines[y] = s
		}
	}
	accent := func(s string) string {
		if l.plain {
			return s
		}
		return "\x1b[1;38;5;51m" + s + "\x1b[0m"
	}
	dim := func(s string) string { return paint(l.plain, 250, s) }
	sep, mark, bar := "  ·  ", "❯ ", "─"
	keys := "↑ ↓ select   Enter confirm   Esc Back"
	if l.plain {
		sep, mark, bar = "  -  ", "> ", "-"
		keys = "Up/Down select   Enter confirm   Esc Back"
	}
	if w < 46 {
		keys = "↑↓ Select  Enter OK  Esc Back"
		if l.plain {
			keys = "Up/Dn  Enter OK  Esc Back"
		}
	}
	// Anchor the selector first. Spend remaining rows on the welcome block.
	line, question, details, choice, footer := h-12, h-11, h-9, h-6, h-2
	if h < 21 {
		line, question, details, choice, footer = h-10, h-9, h-7, h-4, h-1
	}
	if h < 13 {
		line, question, details, choice, footer = h-8, h-7, h-6, h-4, h-1
	}
	if h < 8 {
		line, question, details = -1, -1, -2
	}
	state := "Not connected"
	if l.background != nil {
		state = "Unlocked"
	}
	if line >= 10 && w >= 58 {
		logo := l.look.portrait(l.plain, w-28, h-8)
		if len(logo) > 10 {
			// Compact only the selector spacing, never the face.
			if line < len(logo) {
				line, question, details, choice, footer = h-8, h-7, h-6, h-4, h-1
			}
			start := min(1, line-len(logo))
			for n, part := range logo {
				put(start+n, "  "+part)
			}
			side := func(row int, text string) { lines[start+row] += "    " + text }
			side(4, paint(false, l.look.ink(), "ChatCli")+sep+ansi.Truncate(display, max(1, w-50), "..."))
			side(5, "Local network"+sep+dim(state))
			side(6, "Encrypted peer-to-peer chat")
			side(8, "Change your name with "+accent("/name"))
			side(9, "Type "+accent("/")+" to see all commands.")
			if l.background != nil {
				side(11, inboxStatus(l.background))
			}
		} else {
			for n, part := range logo {
				put(1+n, "  "+part)
			}
			lines[2] += "   " + paint(l.plain, l.look.ink(), "ChatCli") + sep + display
			lines[3] += "   Local network" + sep + dim(state)
			lines[4] += "   Encrypted peer-to-peer chat"
			put(8, "  New: Give your companion a name with "+accent("/name"))
			if l.companion != "" {
				put(8, "  Your name is visible in messages. Change it with "+accent("/name"))
			}
			put(9, "  Type "+accent("/")+" to see all commands.")
			if l.background != nil && line > 10 {
				put(line-1, "  "+inboxStatus(l.background))
			}
		}
	} else if line > 0 {
		put(0, "  "+l.look.face(l.plain)+"  "+paint(l.plain, l.look.ink(), "ChatCli")+sep+display)
		if line >= 4 {
			put(1, "  Local network"+sep+dim(state))
			put(2, "  Encrypted peer-to-peer chat")
		}
		if line >= 6 {
			put(4, "  Type / to see all commands.")
		}
		if l.background != nil && line >= 6 {
			put(line-1, "  "+inboxStatus(l.background))
		}
	}
	if l.hosted {
		if w >= 76 {
			keys += "   Background: chatcli stop"
		} else if line > 0 && w < 58 {
			put(line-1, "  Background: chatcli stop")
		} else {
			keys += "   chatcli stop"
		}
	}
	put(line, " "+accent(strings.Repeat(bar, max(0, w-3))))
	put(question, "  "+accent(l.idle.tr("How would you like to chat?", "选择聊天方式")))
	options := modes
	if l.idle != nil && l.idle.language == "zh" {
		options = []chatMode{
			{label: "私聊", command: "/chats", description: [2]string{"打开已保存的会话，离线也可以写消息。", "启用无线网络后自动投递。"}},
			{label: "群聊", command: "/room", description: [2]string{"每个群使用独立密钥与加密历史。", "使用本机口令解锁。"}},
			{label: "本地测试", command: "/local", description: [2]string{"在同一台电脑打开两个窗口试聊。", "不保留记录，无需网络。"}},
		}
		keys = "↑↓ 选择   Enter 确认   F4 全部会话   Esc 命令"
	}
	mode := options[l.mode]
	desc := mode.description
	if w < 60 && mode.compact[0] != "" {
		desc = mode.compact
	}
	for n, s := range desc {
		put(details+n, "  "+s)
	}
	for n, item := range options {
		label := "  " + fmt.Sprintf("%-17s", item.label)
		if n == l.mode {
			label = accent(mark + fmt.Sprintf("%-17s", item.label))
		}
		put(choice+n, "  "+label+dim(item.command))
	}
	put(footer, "  "+dim(keys))
	return canvas(lines, w, l.plain)
}
func canvas(lines []string, w int, plain bool) tea.View {
	body := bounded(lines, w)
	if !plain {
		// Paint the canvas locally without changing the terminal's default palette.
		const base = "\x1b[48;5;16;38;5;231m"
		for n, s := range strings.Split(body, "\n") {
			lines[n] = base + strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+base) + strings.Repeat(" ", max(0, w-1-ansi.StringWidth(s))) + "\x1b[0m"
		}
		body = strings.Join(lines, "\n")
	}
	return screen(body, false)
}
