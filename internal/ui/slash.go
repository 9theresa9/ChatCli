package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type actionItem struct{ name, description string }

var homeActions = []actionItem{
	{"/wifi", "同一 Wi-Fi 私聊"}, {"/room", "创建或打开长期群聊"}, {"/local", "本机模拟"}, {"/advanced", "高级模式"}, {"/avatar", "选择玩偶"}, {"/help", "使用帮助"}, {"/quit", "退出 ChatCli"},
}
var chatActions = []actionItem{{"/home", "返回首页"}, {"/help", "使用帮助"}, {"/quit", "退出 ChatCli"}}
var advancedActions = append([]actionItem{
	{"/status", "查看连接"}, {"/friends", "好友列表"}, {"/addr", "本机地址"}, {"/color", "选择颜色"}, {"/lan", "选择网卡"}, {"/local", "切回本机监听"}, {"/connect", "连接地址"}, {"/disconnect", "断开连接"}, {"/trust", "核验后添加好友"}, {"/forget", "移除好友"},
}, chatActions...)

func (u *roomUI) actions() []actionItem {
	items := []actionItem{{"/members", "查看群成员"}, {"/history", "上翻聊天记录"}, {"/latest", "回到最新消息"}}
	if u.started && u.snapshot.Self == u.snapshot.Owner {
		items = append(items, actionItem{"/invite", "邀请新成员"})
	}
	return append(items, chatActions...)
}
func (m *model) actions() []actionItem {
	if m.easy == nil {
		return advancedActions
	}
	return chatActions
}

func (m *model) matches(items []actionItem) ([]actionItem, bool) {
	q := strings.TrimSpace(string(m.input))
	if !strings.HasPrefix(q, "/") || strings.HasPrefix(q, "//") {
		return nil, false
	}
	var result []actionItem
	for _, item := range items {
		if strings.HasPrefix(item.name, q) {
			result = append(result, item)
		}
	}
	return result, true
}
func (m *model) clearDraft() { m.input = nil; m.pos = 0; m.overflow = false; m.highlight = 0 }
func unescape(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "//") {
		return strings.Replace(line, "//", "/", 1)
	}
	return line
}

// Only chat editors and the launcher opt in. Forms, including passwords,
// never call this function. Unknown slash input is consumed locally.
func (m *model) slash(k tea.KeyPressMsg, items []actionItem) (string, bool) {
	options, open := m.matches(items)
	if !open {
		return "", false
	}
	n := len(options)
	if m.highlight >= n {
		m.highlight = 0
	}
	switch k.Code {
	case tea.KeyEsc:
		m.clearDraft()
	case tea.KeyUp, tea.KeyDown:
		if n > 0 {
			step := 1
			if k.Code == tea.KeyUp {
				step = -1
			}
			m.highlight = (m.highlight + step + n) % n
		}
	case tea.KeyTab:
		if n > 0 && !m.overflow {
			name := options[m.highlight].name
			m.clearDraft()
			m.insert(name)
		}
	case tea.KeyEnter:
		if m.overflow {
			return "", false
		}
		name := strings.TrimSpace(string(m.input))
		if n > 0 {
			name = options[m.highlight].name
		}
		m.clearDraft()
		return name, true
	default:
		m.highlight = 0
		return "", false
	}
	return "", true
}

func (m *model) commandView(title string, rows []string, items []actionItem, status string) tea.View {
	edit := *m
	w, h := max(1, m.width), max(1, m.height)
	prompt := paint(m.plain, sky, "❯ ")
	if m.plain {
		prompt = "> "
	}
	if m.overflow {
		prompt = "Ctrl+U > "
	}
	if h >= 7 {
		edit.height = h - 2
	}
	v := compose(&edit, title, rows, prompt)
	lines := strings.Split(v.Content, "\n")
	y := len(lines) - 1
	if len(m.input) == 0 && !m.overflow && w >= 22 {
		lines[y] += paint(m.plain, muted, "输入 / 查看命令")
	}
	if matches, open := m.matches(items); open {
		status = "↑↓ 选择   Tab 补全   Enter 执行   Esc 收起"
		if w < 48 {
			status = "↑↓  Tab  Enter  Esc"
		}
		if m.plain {
			status = "Up/Dn Tab Enter Esc"
		}
		limit := max(0, min(len(matches), y-2))
		hi := min(m.highlight, len(matches)-1)
		start := max(0, hi-limit+1)
		if len(matches) == 0 && y > 1 {
			hint := "  未知命令 · Esc 收起"
			fields := strings.Fields(string(m.input))
			for _, item := range items {
				if item.name == fields[0] {
					hint = "  " + item.description + " · 回车执行"
					break
				}
			}
			lines[y-2] = paint(m.plain, muted, hint)
		}
		for i, item := range matches[start : start+limit] {
			marker := "  "
			ink := muted
			if start+i == hi {
				marker = "> "
				ink = sky
			}
			lines[y-1-limit+i] = paint(m.plain, ink, marker+fmt.Sprintf("%-11s", item.name)+" "+item.description)
		}
	}
	if h >= 7 {
		lines = append(lines, rule(m.plain, w), paint(m.plain, muted, "  "+status))
	}
	v.Content = bounded(lines, w)
	v.Cursor.Y = y
	return v
}
