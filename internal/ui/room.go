package ui

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
)

type roomPage int

const (
	unlock roomPage = iota
	repeatPass
	action
	naming
	connection
	adapter
	pick
	compare
	waitingRoom
	talking
	members
	removing
)

type roomUI struct {
	editor               model
	room                 *chat.Room
	dir                  string
	color                int
	fresh, back, started bool
	page                 roomPage
	confirmation         []byte
	note, target         string
	adapters             []network.Adapter
	snapshot             chat.RoomView
	end, offset          int
}

func runRoom(o Options, l *launch) error {
	u := &roomUI{dir: o.Dir, color: l.avatar, fresh: !chat.HasRoom(o.Dir), editor: model{console: &console{plain: o.Plain}, width: 80, height: 24}}
	_, e := tea.NewProgram(u, colors(o.Plain)).Run()
	clear(u.editor.input)
	clear(u.confirmation)
	if u.room != nil {
		if err := u.room.Close(); e == nil {
			e = err
		}
	}
	l.back = u.back
	return e
}
func (u *roomUI) Init() tea.Cmd { return pulse() }
func (u *roomUI) reset() {
	clear(u.editor.input)
	u.editor.input = nil
	u.editor.pos = 0
	u.editor.overflow = false
}
func (u *roomUI) refresh() {
	if u.room == nil {
		return
	}
	u.snapshot = u.room.View(u.end)
	if u.page == waitingRoom {
		s := u.snapshot
		for _, p := range s.Members {
			if p.ID == u.target {
				u.page = talking
				u.note = ""
				return
			}
		}
		if s.Pending == "" {
			u.page = pick
			u.note = "已超时，请双方重新核对"
		}
	}
}
func (u *roomUI) exit() (tea.Model, tea.Cmd) { u.back = true; return u, tea.Quit }
func (u *roomUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m := &u.editor
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case refresh:
		u.refresh()
		return u, pulse()
	case tea.PasteMsg:
		if u.page <= repeatPass || u.page == naming {
			m.insert(v.Content)
		}
		if u.page == talking {
			m.insert(strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(v.Content))
		}
	case tea.KeyPressMsg:
		if v.String() == "ctrl+c" || v.String() == "ctrl+d" {
			return u, tea.Quit
		}
		if u.page == talking {
			if name, handled := m.slash(v, u.actions()); handled {
				switch name {
				case "":
					return u, nil
				case "/home":
					return u.exit()
				case "/quit", "/exit":
					return u, tea.Quit
				case "/help":
					u.note = "输入 / 选命令，// 发送斜线，Esc 锁定"
				case "/members":
					u.page = members
				case "/invite":
					if u.started && u.snapshot.Self == u.snapshot.Owner {
						u.page = pick
					} else {
						u.note = "仅联网群主可以邀请"
					}
				case "/history":
					u.scroll(true)
				case "/latest":
					u.end = 0
					u.refresh()
				default:
					u.note = "未知命令，输入 / 查看命令"
				}
				return u, nil
			}
		}
		if v.Code == tea.KeyEsc {
			u.reset()
			u.note = ""
			switch u.page {
			case compare, waitingRoom:
				u.room.Confirm("")
				u.page = pick
			case removing:
				u.page = members
			case members:
				u.page = talking
			case pick:
				if u.snapshot.Owner != "" {
					u.page = talking
				} else {
					return u.exit()
				}
			case adapter:
				u.page = connection
			case naming:
				u.page = action
			case talking:
				if u.end != 0 {
					u.end = 0
					u.refresh()
				} else {
					return u.exit()
				}
			default:
				return u.exit()
			}
			return u, nil
		}
		if u.page == compare || u.page == removing {
			if strings.EqualFold(v.Text, "n") {
				if u.page == compare {
					u.page = pick
				} else {
					u.page = members
				}
				return u, nil
			}
			if strings.EqualFold(v.Text, "y") && m.width >= 42 && m.height >= 16 {
				if u.page == removing {
					if u.room.Remove(u.target) != nil {
						u.note = "移除失败"
					}
					u.page = members
				} else if u.room.Confirm(u.target) {
					u.page = waitingRoom
				} else {
					u.note = "成员已满或授权失效"
					u.page = pick
				}
				u.refresh()
			}
			return u, nil
		}
		if u.page == waitingRoom {
			return u, nil
		}
		if u.page == talking {
			switch v.Code {
			case tea.KeyF2, tea.KeyF3:
				if len(m.input) > 0 {
					u.note = "请先发送或清空草稿"
					return u, nil
				}
				if v.Code == tea.KeyF3 {
					u.page = members
				} else if u.snapshot.Owner == u.snapshot.Self && u.started {
					u.page = pick
				} else {
					u.note = "仅联网的群主可以邀请"
				}
				return u, nil
			case tea.KeyPgUp, tea.KeyPgDown:
				u.scroll(v.Code == tea.KeyPgUp)
				return u, nil
			}
		}
		if v.Code == tea.KeyEnter {
			if m.overflow {
				u.reset()
				u.note = "输入太长或含控制字符，已清空"
				return u, nil
			}
			u.note = ""
			if u.page <= repeatPass {
				u.unlock()
			} else {
				u.enter(string(m.input))
			}
			u.reset()
			u.refresh()
		} else if u.page <= repeatPass || u.page == naming || u.page == talking || v.Code == tea.KeyBackspace || len(m.input) < 3 && len(v.Text) == 1 && strings.Contains("0123456789", v.Text) {
			m.edit(v)
		}
	}
	return u, nil
}
func (u *roomUI) unlock() {
	pass := []byte(string(u.editor.input))
	defer clear(pass)
	if len(u.editor.input) < 8 || len(pass) > 512 {
		u.note = "至少 8 个字符，最多 512 字节"
		return
	}
	if u.fresh && u.page == unlock {
		u.confirmation = bytes.Clone(pass)
		u.page = repeatPass
		return
	}
	if u.fresh {
		same := bytes.Equal(u.confirmation, pass)
		clear(u.confirmation)
		u.confirmation = nil
		u.page = unlock
		if !same {
			u.note = "两次不一致，请重新设置"
			return
		}
	}
	r, e := chat.OpenRoom(u.dir, pass, u.fresh, u.color)
	if e != nil {
		u.note = "无法打开，请检查口令、记录和其他窗口"
		return
	}
	u.room = r
	u.page = action
	u.refresh()
	if u.snapshot.Owner != "" {
		u.page = connection
	}
}
func (u *roomUI) start(a network.Adapter) {
	if u.room.Start(a) != nil {
		u.note = "无法启动发现，请检查网卡和端口"
		return
	}
	u.started = true
	u.page = talking
	if u.snapshot.Owner == "" {
		u.page = pick
	}
}
func (u *roomUI) enter(line string) {
	n, _ := strconv.Atoi(line)
	s := u.snapshot
	switch u.page {
	case action:
		if n == 1 {
			u.page = naming
			return
		}
		if n == 2 {
			u.page = connection
			return
		}
	case naming:
		if strings.TrimSpace(line) == "" || u.room.Create(line) != nil {
			u.note = "群名需为 1–64 字节的可显示字符"
			return
		}
		u.page = connection
		return
	case connection:
		switch n {
		case 1:
			u.adapters, _ = network.Adapters(true)
			u.page = adapter
			return
		case 2:
			u.start(network.Adapter{})
			return
		case 3:
			if s.Owner != "" {
				u.page = talking
				return
			}
		}
	case adapter:
		if n >= 1 && n <= len(u.adapters) {
			u.start(u.adapters[n-1])
			return
		}
	case pick:
		if n >= 1 && n <= len(s.Nearby) {
			u.target = s.Nearby[n-1].ID
			u.page = compare
			return
		}
	case members:
		if s.Self == s.Owner && n >= 1 && n <= len(s.Members) && s.Members[n-1].ID != s.Self {
			u.target = s.Members[n-1].ID
			u.page = removing
			return
		}
	case talking:
		if strings.TrimSpace(line) == "" {
			return
		}
		if u.room.Send(unescape(line)) != nil {
			u.note = "未保存，请检查长度或磁盘"
		} else {
			u.end = 0
		}
		return
	}
	u.note = "请选择有效编号"
}
func (u *roomUI) View() tea.View {
	m := u.editor
	s := u.snapshot
	plain := m.plain
	title := "  " + paint(plain, sky, "ChatCli") + "    长期群聊"
	if s.Name != "" {
		title += "    " + s.Name
	}
	prompt := "  选择 > "
	var lines []string
	var status string
	add := func(v string) { lines = append(lines, "  "+v) }
	switch u.page {
	case unlock, repeatPass:
		prompt = "  口令 > "
		if u.fresh {
			add("设置本机历史口令，至少 8 个字符。")
			add("忘记无法恢复。请勿与群友共享。")
		} else {
			add("输入本机历史口令，打开上次的群。")
		}
		if u.page == repeatPass {
			add("再输入一次确认")
		}
		add("Esc 返回首页")
		m.input = []rune(strings.Repeat("*", len(m.input)))
	case action:
		add("1   创建群")
		add("2   加入群")
		add("每个数据目录保存一个长期群。")
	case naming:
		prompt = "  群名 > "
		add("取一个简短的群名，回车保存。")
	case connection:
		add("1   同一 Wi-Fi    选择网卡后上线")
		add("2   本机群聊      各窗口使用不同 -dir")
		if s.Owner != "" {
			add("3   离线打开      查看历史或写下消息")
		}
		add("")
		add("Esc 锁定并返回首页")
	case adapter:
		add("选择可信 Wi-Fi 网卡，将广播设备 ID、颜色和端口。")
		for i, a := range u.adapters {
			name := a.Interface.Name
			if !textsafe.Printable(name, 80) {
				name = "网卡"
			}
			add(fmt.Sprintf("%d   %s  %s", i+1, a.IP, name))
		}
		if len(u.adapters) == 0 {
			add("未找到可用网卡，Esc 返回")
		}
	case pick:
		add("我是 " + chat.Nickname(s.Self))
		if s.Owner == "" {
			add("选择群主。请群主按 F2 选择你。")
		} else {
			add("选择要邀请的人。请对方选择加入群。")
		}
		if len(s.Nearby) == 0 {
			add("正在寻找附近设备…")
		}
		for i, d := range s.Nearby {
			add(fmt.Sprintf("%d   %s  %s", i+1, mini(plain, d.Color), chat.Nickname(d.ID)))
		}
		add("Esc 返回")
	case compare, removing:
		if m.width < 42 || m.height < 16 {
			return screen("请放大到至少 42 列、16 行再核对。Esc 返回", false)
		}
		add("我的指纹    " + chat.Nickname(s.Self))
		add(chat.Fingerprint(s.Self))
		add("")
		add("对方指纹    " + chat.Nickname(u.target))
		add(chat.Fingerprint(u.target))
		add("")
		add("双方交叉核对完整指纹，一致才按 Y。")
		prompt = "  Y 确认   N 取消"
		if s.Owner == "" {
			add("确认后由这位群主管理群成员。")
		}
		if u.page == removing {
			lines = lines[:len(lines)-1]
			add("移除这台设备？已有历史无法收回。")
			prompt = "  Y 移除   N 取消"
		}
	case waitingRoom:
		add("等待对方确认，最多一分钟。Esc 取消")
		prompt = "  等待中"
	case members:
		for i, p := range s.Members {
			state := "离线"
			if p.Online {
				state = paint(plain, sky, "在线")
			}
			if p.ID == s.Owner {
				state += "  群主"
			}
			if p.ID == s.Self {
				state += "  我"
			}
			add(fmt.Sprintf("%2d  %s  %s  %s", i+1, mini(plain, p.Color), chat.Nickname(p.ID), state))
		}
		prompt = "  Esc 返回"
		if s.Owner == s.Self {
			prompt = "  Esc 返回    移除成员编号 > "
		}
	case talking:
		online := 0
		for _, p := range s.Members {
			if p.Online {
				online++
			}
		}
		if u.started {
			title += fmt.Sprintf("   %d/%d 在线", online, len(s.Members))
		} else {
			title += "    离线"
		}
		hints := "F3 成员   PgUp 历史   Esc 锁定"
		if u.started && s.Owner == s.Self {
			hints = "F2 邀请   " + hints
		}
		if u.end > 0 {
			hints = "历史 · PgUp / PgDn 翻页   Esc 回到最新"
		}
		status = hints
		lines = u.logLines()
		if u.end != 0 {
			lines = lines[:max(1, len(lines)-u.offset)]
		}
		prompt = paint(plain, sky, "  > ")
	}
	if u.note != "" {
		add(u.note)
	}
	if s.Problem != "" {
		add(s.Problem)
	}
	width := max(1, m.width-1)
	if u.page == talking {
		return m.commandView(title, lines, u.actions(), status)
	}
	rows := strings.Split(ansi.Hardwrap(strings.Join(lines, "\n"), width, true), "\n")
	return compose(&m, title, rows, prompt)
}

func (u *roomUI) logLines() []string {
	s := u.snapshot
	plain := u.editor.plain
	var lines []string
	for _, p := range s.Posts {
		name := chat.Nickname(p.Author)
		if s.Self == p.Author {
			name = "我"
		}
		lines = append(lines, "  "+mini(plain, p.Color)+" "+name+" > "+p.Text)
	}
	return strings.Split(ansi.Hardwrap(strings.Join(lines, "\n"), max(1, u.editor.width-1), true), "\n")
}

// Move by rendered lines within a bounded window, including a single
// multi-screen post. Move the window only after reaching its boundary.
func (u *roomUI) scroll(up bool) {
	step := max(1, u.editor.height-6)
	if u.end == 0 {
		if !up || u.snapshot.Total == 0 {
			return
		}
		u.end = u.snapshot.Total
		u.offset = 0
	}
	limit := max(0, len(u.logLines())-step)
	if up {
		if u.offset < limit {
			u.offset = min(limit, u.offset+step)
			return
		}
		if u.end > len(u.snapshot.Posts) {
			u.end -= len(u.snapshot.Posts)
			u.offset = 0
			u.refresh()
		}
	} else if u.offset > 0 {
		u.offset = max(0, u.offset-step)
	} else if u.end >= u.snapshot.Total {
		u.end = 0
		u.refresh()
	} else {
		u.end = min(u.snapshot.Total, u.end+100)
		u.refresh()
		u.offset = max(0, len(u.logLines())-step)
	}
}
