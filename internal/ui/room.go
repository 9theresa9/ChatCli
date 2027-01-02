package ui

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	restore
	customCount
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
	searchUnlock
)

type roomUI struct {
	owner                         *Session
	background                    bool
	private                       *chat.Client
	searching                     *roomSearch
	inbox                         string
	editor                        model
	room                          *chat.Room
	dir                           string
	slot, switchTo                int
	fresh, back, started          bool
	page                          roomPage
	confirmation                  []byte
	note, target                  string
	adapters                      []network.Adapter
	snapshot                      chat.RoomView
	end, offset, first, selection int
}

func (u *roomUI) close() error {
	u.editor.stopAI()
	u.editor.flushDraft()
	clear(u.editor.input[:cap(u.editor.input)])
	clear(u.confirmation)
	room := u.room
	if room != nil && u.owner != nil && u.background && u.started {
		room.Confirm("")
		room.Files.CancelPreview()
		if u.owner.rooms == nil {
			u.owner.rooms = make(map[int]*chat.Room)
		}
		u.owner.rooms[max(1, u.slot)] = room
		if u.owner.roomAccess != nil {
			u.owner.roomAccess[max(1, u.slot)] = true
		}
		room = nil
	}
	*u = roomUI{} // queued ticks must not retain the unlocked view
	if room != nil {
		return room.Close()
	}
	return nil
}

type roomTick struct{ owner *roomUI }

func (u *roomUI) Init() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return roomTick{u} })
}
func (u *roomUI) reset() {
	clear(u.editor.input[:cap(u.editor.input)])
	u.editor.input = nil
	u.editor.pos = 0
	u.editor.overflow = false
}
func (u *roomUI) refresh() {
	if u.room == nil {
		return
	}
	u.snapshot = u.room.ViewFrom(u.first, u.end)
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
			u.note = "Timed out. Verify again on both devices."
		}
	}
}
func (u *roomUI) exit() (tea.Model, tea.Cmd) { u.back = true; return u, tea.Quit }
func (u *roomUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m := &u.editor
	if u.room != nil && u.page == talking && !m.pathMode {
		changed := u.snapshot.Self != m.draft.scope
		m.bindDraft(u.room, u.snapshot.Self)
		if key, ok := msg.(tea.KeyPressMsg); ok && changed && key.Code == tea.KeyEnter && m.draft.text != "" {
			return u, nil
		}
		if m.draftKey(msg) {
			return u, nil
		}
		defer func() {
			if u.page == talking {
				m.captureDraft()
			} else {
				m.flushDraft()
			}
		}()
	}
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case tea.FocusMsg:
		m.blurred = false
	case tea.BlurMsg:
		m.blurred = true
	case aiResult:
		m.finishAI(v, u.snapshot.Self)
	case roomTick:
		if v.owner != u {
			return u, nil
		}
		u.readVisible()
		u.refresh()
		return u, u.Init()
	case tea.PasteMsg:
		if u.page <= repeatPass || u.page == searchUnlock || u.page == naming || u.page == customCount {
			m.insert(v.Content)
		}
		if u.page == talking {
			m.insert(strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(v.Content))
		}
	case tea.KeyPressMsg:
		if v.String() == "ctrl+c" || v.String() == "ctrl+d" {
			return u, tea.Quit
		}
		if u.page == searchUnlock {
			u.searchKey(v)
			return u, nil
		}
		if u.page == restore || u.page == customCount {
			return u.restoreKey(v)
		}
		if u.page == talking {
			if u.room != nil && m.pathMode {
				return u, m.pathKey(v, u.room.Files)
			}
			if name, handled := m.slash(v, u.actions()); handled {
				if result, ok := m.custom(name); ok {
					m.overlay = result
					return u, nil
				}
				if name == "/room" || strings.HasPrefix(name, "/room ") {
					slot, ok := roomNumber(name)
					switch {
					case !ok:
						u.note = roomHelp
					case slot == max(1, u.slot):
						u.note = "Already in this room."
					default:
						u.switchTo = slot
					}
					return u, nil
				}
				if name == "/search" || strings.HasPrefix(name, "/search ") {
					u.search(name)
					return u, nil
				}
				if name == "/reply" || strings.HasPrefix(name, "/reply ") {
					n, body, ok := parseReply(name)
					if !ok {
						u.note = replyHelp
					} else if err := u.room.Reply(n, chat.RoomText(m.name, body)); err != nil {
						u.note = err.Error()
					} else {
						u.note, m.overlay = "", ""
						u.end, u.offset = 0, 0
						u.refresh()
					}
					return u, nil
				}
				if name == "/read" || strings.HasPrefix(name, "/read ") {
					n, _ := strconv.Atoi(strings.TrimPrefix(name, "/read "))
					u.note = "Use /read N for a received message on this page."
					for _, p := range u.snapshot.Posts {
						if n == p.Number && u.room.MarkRead(n) {
							u.note = "Marked read"
							break
						}
					}
					return u, nil
				}
				if name == "/ai" || strings.HasPrefix(name, "/ai ") {
					return u, m.askAI(name, u.snapshot.Self, u.room)
				}
				if name == "/unread" && u.room != nil {
					u.jumpUnread()
					return u, nil
				}
				if text, ok := u.roomTools(name); ok {
					m.overlay = text
					u.note = ""
					u.end = 0
					u.offset = 0
					u.refresh()
					return u, nil
				}
				if u.historyCommand(name) {
					return u, nil
				}
				if u.room != nil {
					if cmd, ok := m.fileCommand(u.room.Files, name); ok {
						return u, cmd
					}
				}
				switch name {
				case "":
					return u, nil
				case "/rooms":
					m.overlay = roomList(u.dir, u.owner, u)
				case "/background on", "/background off", "/background":
					if u.owner == nil || !u.started {
						u.note = "Start an online room in desktop mode first."
						return u, nil
					}
					if name != "/background" {
						u.background = name == "/background on"
					}
					u.note = fmt.Sprintf("Keep room running after /home or detach: %t. /leave locks it.", u.background)
				case "/home", "/leave":
					if name == "/leave" {
						u.background = false
					}
					return u.exit()
				case "/quit", "/exit":
					return u, tea.Quit
				case "/help":
					m.overlay = "/ Commands   // Send a slash   Esc Back\n" + roomHelp + "\n" + replyHelp + "\n" + searchHelp + "\n" + notifyHelp + "\n" + actionHelp + "\n" + groupHelp + "\n/mention N text · /background on|off · /confirm all includes offline members"
				case "/members":
					u.page = members
				case "/invite":
					if u.started && u.snapshot.Self == u.snapshot.Owner {
						u.page = pick
					} else {
						u.note = "Only the online owner can invite people"
					}

				case "/latest":
					u.end = 0
					u.refresh()
				default:
					u.note = "Unknown command. Type / for commands."
				}
				return u, nil
			}
		}
		if v.Code == tea.KeyEsc {
			if u.page == talking {
				if u.room != nil && m.dismiss(u.room.Files) {
					return u, nil
				}
				if u.note != "" {
					u.note = ""
					return u, nil
				}
			}
			u.reset()
			u.note = ""
			switch u.page {
			case repeatPass:
				clear(u.confirmation)
				u.confirmation = nil
				u.page = unlock
			case connection:
				if u.snapshot.Owner == "" {
					u.page = action
				} else {
					return u.exit()
				}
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
						u.note = "Could not remove member"
					}
					u.page = members
				} else if u.room.Confirm(u.target) {
					u.page = waitingRoom
				} else {
					u.note = "Room full or approval expired"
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
					u.note = "Send or clear your draft first"
					return u, nil
				}
				if v.Code == tea.KeyF3 {
					u.page = members
				} else if u.snapshot.Owner == u.snapshot.Self && u.started {
					u.page = pick
				} else {
					u.note = "Only the online owner can invite people"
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
				u.note = "Input cleared. Too long or contains control characters."
				return u, nil
			}
			u.note = ""
			if u.page <= repeatPass {
				u.unlock()
			} else {
				u.enter(string(m.input))
				if u.page == talking && u.note != "" && m.draft.scope != "" {
					return u, nil
				}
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
		u.note = "Use at least 8 characters and at most 512 bytes"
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
			u.note = "Passphrases differ. Try again."
			return
		}
	}
	if r := u.parked(max(1, u.slot)); r != nil {
		if !r.Resume(pass) {
			u.note = "Cannot unlock this room."
			return
		}
		delete(u.owner.rooms, max(1, u.slot))
		u.background, u.started, u.room, u.page = true, true, r, talking
		u.limit(50)
		return
	}
	r, e := chat.OpenRoomSlot(u.dir, max(1, u.slot), pass, u.fresh, loadLook(u.dir).tint())
	if e != nil {
		u.note = "Cannot unlock. Check your passphrase, files and other sessions."
		return
	}
	r.SetExtensions(u.editor.extensions)
	u.room = r
	u.first = r.Count()
	u.page = action
	u.refresh()
	if u.snapshot.Owner != "" {
		u.selection = 1
		u.page = restore
	}
}
func (u *roomUI) showAdapters(items []network.Adapter, err error) {
	u.page = adapter
	u.adapters = items
	u.note = ""
	if err != nil {
		u.note = adapterWarning
	}
}
func (u *roomUI) start(a network.Adapter) {
	if u.room.Start(a) != nil {
		u.note = "Discovery failed. Check your adapter and ports."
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
			u.note = "Use a printable room name of 1 to 64 bytes"
			return
		}
		u.page = connection
		return
	case connection:
		switch n {
		case 1:
			u.showAdapters(network.Adapters(true))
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
		if u.room.Send(chat.RoomText(u.editor.name, unescape(line))) != nil {
			u.note = "Not saved. Check message length or disk space."
		} else {
			u.end = 0
		}
		return
	}
	u.note = "Enter a number from the list"
}
func (u *roomUI) View() tea.View {
	m := u.editor
	s := u.snapshot
	plain := m.plain
	title := "  " + paint(plain, sky, "ChatCli") + fmt.Sprintf(m.idle.tr("    Room #%d", "    群聊 #%d"), max(1, u.slot))
	if s.Name != "" {
		title += "    " + s.Name
	}
	prompt := "  Choose > "
	var lines []string
	var status string
	add := func(v string) { lines = append(lines, "  "+v) }
	switch u.page {
	case restore, customCount:
		return u.restoreView()
	case searchUnlock:
		add(fmt.Sprintf("Search room #%d offline. Enter skips this room. Esc cancels.", u.searching.remaining[0]))
		prompt = "  Passphrase > "
		m.input = []rune(strings.Repeat("*", len(m.input)))
	case unlock, repeatPass:
		prompt = "  Passphrase > "
		if u.fresh {
			add(m.idle.tr("Set a local history passphrase of at least 8 characters.", "请设置至少 8 个字符的本地历史口令。"))
			add(m.idle.tr("Keep it private. A lost passphrase cannot be recovered.", "请妥善保管，口令丢失无法恢复。"))
		} else {
			add(m.idle.tr("Enter your local passphrase to reopen your room.", "输入本机口令打开群聊。"))
		}
		if u.page == repeatPass {
			add("Repeat to confirm")
		}
		add(m.idle.tr("Esc Back", "Esc 返回"))
		m.input = []rune(strings.Repeat("*", len(m.input)))
	case action:
		add(m.idle.tr("1   Create a room", "1   创建群聊"))
		add(m.idle.tr("2   Join a room", "2   加入群聊"))
		add("Other rooms: /rooms from home.")
		add(m.idle.tr("Esc Back", "Esc 返回"))
	case naming:
		prompt = "  Room name > "
		add("Name your room and press Enter.")
		add("Esc Cancel")
	case connection:
		add(m.idle.tr("1   Same Wi-Fi    Choose an adapter", "1   同一无线网络    选择网卡"))
		add(m.idle.tr("2   Local room    Use a separate -dir per window", "2   本机测试    各窗口单独指定 -dir"))
		if s.Owner != "" {
			add(m.idle.tr("3   Open offline  Read history or write messages", "3   离线打开    查看记录或写消息"))
		}
		add("")
		if s.Owner == "" {
			add(m.idle.tr("Esc Back", "Esc 返回"))
		} else {
			add("Esc Lock and return home")
		}
	case adapter:
		add("Use trusted Wi-Fi. Your device ID, color and port will be visible.")
		for i, a := range u.adapters {
			name := a.Interface.Name
			if !textsafe.Printable(name, 80) {
				name = "Adapter"
			}
			add(fmt.Sprintf("%d   %s  %s", i+1, a.IP, name))
		}
		if len(u.adapters) == 0 && u.note == "" {
			add("No adapters found.")
		}
		add(m.idle.tr("Esc Back", "Esc 返回"))
	case pick:
		add("You are " + chat.Nickname(s.Self))
		if s.Owner == "" {
			add("Select the owner. Ask them to press F2 and select you.")
		} else {
			add("Select someone to invite. Ask them to join a room.")
		}
		if len(s.Nearby) == 0 {
			add("Looking for nearby devices...")
		}
		for i, d := range s.Nearby {
			add(fmt.Sprintf("%d   %s  %s", i+1, mini(plain, d.Color), chat.Nickname(d.ID)))
		}
		add(m.idle.tr("Esc Back", "Esc 返回"))
	case compare, removing:
		if m.width < 42 || m.height < 16 {
			return screen("Esc Back   Resize to 42 x 16 to verify.", false)
		}
		add("Your fingerprint    " + chat.Nickname(s.Self))
		add(chat.Fingerprint(s.Self))
		add("")
		add("Their fingerprint    " + chat.Nickname(u.target))
		add(chat.Fingerprint(u.target))
		add("")
		add(m.idle.tr("Check both fingerprints before Y.", "按 Y 前请核对双方完整指纹。"))
		prompt = "  Y Confirm   N Cancel   Esc Back"
		if s.Owner == "" {
			add("This owner will manage membership.")
		}
		if u.page == removing {
			lines = lines[:len(lines)-1]
			add("Remove device? They keep past messages.")
			prompt = "  Y Remove   N Cancel   Esc Back"
		}
	case waitingRoom:
		add("Waiting for confirmation (60s).")
		add("Esc Cancel")
		prompt = "  Waiting"
	case members:
		for i, p := range s.Members {
			state := "offline"
			if p.Online {
				state = paint(plain, sky, "online")
			}
			if p.ID == s.Owner {
				state += "  Owner"
			}
			if p.ID == s.Self {
				state += "  Me"
			}
			add(fmt.Sprintf("%2d  %s  %s  %s", i+1, mini(plain, p.Color), u.memberLabel(p.ID), state))
		}
		prompt = "  Esc Back"
		if s.Owner == s.Self {
			prompt = "  Esc Back    Remove member # > "
		}
	case talking:
		online := 0
		for _, p := range s.Members {
			if p.Online {
				online++
			}
		}
		if u.started {
			title += fmt.Sprintf("   %d/%d online", online, len(s.Members))
		} else {
			title += "    offline"
		}
		escape, hints := m.idle.tr("Esc Lock", "Esc 锁定"), m.idle.tr("F3 Members   PgUp History   F6 Draft", "F3 成员   PgUp 历史   F6 草稿")
		if u.background {
			escape = "Esc Background"
		}
		if u.started && s.Owner == s.Self {
			hints += "   F2 Invite"
		}
		if u.end > 0 {
			escape, hints = "Esc Latest", "History   PgUp / PgDn Scroll"
		}
		if u.note != "" || m.overlay != "" || len(m.input) > 0 || m.overflow {
			escape = "Esc Back"
		}
		if u.room != nil && u.room.Files.Previewing() {
			escape = "Esc Cancel"
		}
		status = escape + "   " + hints
		if u.inbox != "" {
			status += "  " + u.inbox
		}
		lines = u.logLines()
		if u.end != 0 {
			lines = lines[:max(1, len(lines)-u.offset)]
		}
		prompt = paint(plain, sky, "  > ")
	}
	if u.note != "" {
		lines = append(lines, strings.Split(ansi.Hardwrap("  "+u.note, max(1, m.width-1), true), "\n")...)
	}
	if s.Problem != "" {
		add(s.Problem)
	}
	width := max(1, m.width-1)
	if u.page == talking {
		if u.room != nil {
			lines = m.fileRows(lines, u.room.Files)
		}
		return m.commandView(title, lines, u.actions(), status)
	}
	rows := strings.Split(ansi.Hardwrap(strings.Join(lines, "\n"), width, true), "\n")
	return compose(&m, title, rows, prompt)
}

func (u *roomUI) postLine(p chat.Post) string {
	name := u.memberLabel(p.Author)
	if u.snapshot.Self == p.Author {
		name = "Me"
	}
	receipt := ""
	if p.Recipients > 0 {
		receipt = fmt.Sprintf("Delivered %d/%d  Read %d/%d", p.Delivered, p.Recipients, p.Read, p.Recipients)
	}
	body := strings.ReplaceAll(p.Text, "@"+u.snapshot.Self, "@you")
	return "  " + messageLine(u.editor.plain, p.Color, p.Number, p.At, name+" > "+renderCode(body, u.editor.plain), strings.TrimSpace(receipt+" "+p.Label()))
}
func (u *roomUI) logLines() []string {
	var lines []string
	for _, p := range u.snapshot.Posts {
		lines = append(lines, u.postLine(p))
	}
	return strings.Split(ansi.Hardwrap(strings.Join(lines, "\n"), max(1, u.editor.width-1), true), "\n")
}

// Move by rendered lines within a bounded window, including a single
// multi-screen post. Move the window only after reaching its boundary.
func (u *roomUI) scroll(up bool) {
	step := max(1, u.editor.height-6)
	if u.end == 0 {
		if !up || len(u.snapshot.Posts) == 0 {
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
		if u.end-u.first > 100 {
			u.end -= 100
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
