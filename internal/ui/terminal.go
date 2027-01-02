package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// Session is leased to one terminal at a time. Opted-in rooms and private clients survive
// detachment. The process owner calls Close after the lease ends.
type Session struct {
	rooms      map[int]*chat.Room
	roomAccess map[int]bool
	idle       idleLock
	alerts     *alerts
	Extensions *extension.Registry
	private    *chat.Client
	unlocked   atomic.Bool
}

func (s *Session) Unlocked() bool { return s.unlocked.Load() }
func (s *Session) set(c *chat.Client) {
	if s != nil {
		s.private = c
		s.unlocked.Store(c != nil)
	}
}

func (s *Session) closeRooms() error {
	if s == nil {
		return nil
	}
	var err error
	for slot, r := range s.rooms {
		err = errors.Join(err, r.Close())
		delete(s.rooms, slot)
	}
	return err
}
func (s *Session) Close() error {
	err := s.closeRooms()
	if s.private == nil {
		return err
	}
	err = errors.Join(err, s.private.Shutdown())
	s.set(nil)
	return err
}

type Options struct {
	idle                         *idleLock
	alerts                       *alerts
	Bell, Desktop                Notifier
	Extensions                   *extension.Registry
	session                      *Session
	display                      func(tea.Model) error
	Dir, LAN, Color              string
	Port                         int
	Plain, Still, Line, Advanced bool
}

func Run(o Options) error {
	o.idle = &idleLock{}
	if err := o.Detect(); err != nil {
		return err
	}
	if err := o.initAlerts(); err != nil {
		return err
	}
	if o.Bell == nil {
		o.Bell = terminalBell
	}
	o.alerts.attach(o.Bell)
	defer o.alerts.attach(nil)
	direct := o.Advanced || o.Line || o.LAN != ""
	if !term.IsTerminal(os.Stdin.Fd()) {
		if !o.Line {
			return fmt.Errorf("Interactive mode requires a terminal")
		}
		pass, e := pipePass(o.Dir)
		if e != nil {
			return e
		}
		return run(o, &launch{choice: 3, pass: pass})
	}
	return interact(o, direct)
}
func (s *Session) Attach(o Options, display func(tea.Model) error) error {
	if err := s.LockIfIdle(time.Now()); err != nil {
		return err
	}
	// A parked room must be unlocked again in each new terminal before its
	// name, unread count or preview can be displayed.
	s.roomAccess = make(map[int]bool)
	defer clear(s.roomAccess)
	o.idle = &s.idle
	o.session = s
	o.Extensions = s.Extensions
	if s.alerts == nil {
		if err := o.initAlerts(); err != nil {
			return err
		}
		s.Extensions, s.alerts = o.Extensions, o.alerts
	}
	o.alerts = s.alerts
	o.alerts.attach(o.Bell)
	defer o.alerts.attach(nil)
	o.display = display
	if s.private != nil {
		gate := &launcher{launch: &launch{idle: o.idle, dir: o.Dir, plain: o.Plain, hosted: true}, resume: s.private}
		gate.askPass(5)
		gate.password.fresh = false
		defer gate.password.wipe()
		err := display(gate)
		if gate.expired {
			return errors.Join(err, s.Close())
		}
		if err != nil || gate.choice == 0 {
			return err
		}
	}
	return interact(o, false)
}
func (o Options) show(m tea.Model) error {
	if o.display != nil {
		return o.display(m)
	}
	_, err := tea.NewProgram(m, colors(o.Plain)).Run()
	return err
}
func interact(o Options, direct bool) error {
	var bg *chat.Client
	if o.session != nil {
		bg = o.session.private
	}
	defer func() {
		if o.session != nil {
			o.session.set(bg)
			if bg != nil {
				bg.Detach()
			}
		} else if bg != nil {
			bg.Close()
		}
	}()
	notice := ""
	for {
		l := &launch{idle: o.idle, alerts: o.alerts, extensions: o.Extensions, owner: o.session, hosted: o.session != nil, background: bg, prompt: notice != "" || bg != nil, dir: o.Dir, companion: loadName(o.Dir), notice: notice, plain: o.Plain, look: loadLook(o.Dir)}
		if bg != nil {
			l.companion = bg.DisplayName()
		}
		notice = ""
		app := &launcher{launch: l}
		var initial *privatePrompt
		if direct {
			app.askPass(3)
			initial = app.password
			direct = false
		}
		err := o.show(app)
		bg = l.background
		if app.password != nil {
			app.password.wipe()
		}
		if err != nil || l.choice == 0 {
			clear(l.pass)
		}
		if closeErr := app.closeRoom(); err == nil {
			err = closeErr
		}
		if app.expired && o.session != nil {
			bg = nil
			return errors.Join(err, o.session.Close())
		}
		if err != nil {
			return err
		}
		if l.choice == 0 {
			return nil
		}
		if initial == nil || app.password != initial {
			o.LAN = ""
			o.Line = false
		}
		wasLine := o.Line
		err = run(o, l)
		o.LAN = ""
		o.Line = false
		bg = l.background
		if err != nil {
			if !wasLine {
				notice = err.Error()
				continue
			}
			return err
		}
		if !l.back {
			return nil
		}
	}
}

func run(o Options, l *launch) error {

	cfg := chat.Config{Extensions: o.Extensions, Background: o.session != nil, ContactsOnly: l.choice == 5, Color: loadLook(o.Dir).tint(), Name: loadName(o.Dir), Dir: o.Dir, LAN: o.LAN, Port: o.Port, Guided: l.choice == 1 || l.choice == 2, Simulation: l.choice == 2, Adapter: l.selected}
	if l.choice == 1 {
		cfg.LAN = l.selected.IP.String()
	}
	var n *chat.Client
	var err error
	if l.background != nil && (l.choice == 1 || l.choice == 5 || l.choice == 3 && !l.background.Guided()) {
		n = l.background
		if l.choice == 1 && !n.LAN() {
			if err := n.EnableWiFi(l.selected); err != nil {
				return err
			}
		}
	} else {
		if !cfg.Simulation {
			if l.background != nil {
				l.background.Close()
				l.background = nil
				o.session.set(nil)
			}
			cfg.Pass = l.pass
		}
		n, err = chat.Open(cfg)
		clear(cfg.Pass)
		if err != nil {
			return err
		}
	}
	if l.choice == 1 || l.choice == 5 {
		l.background = n
		n.SelectPeer("")
	} else if o.session != nil && l.choice == 3 {
		l.background = n
	} else {
		defer n.Close()
	}
	o.session.set(l.background)
	u := &console{idle: o.idle, alerts: o.alerts, extensions: o.Extensions, hosted: o.session != nil, dir: o.Dir, Client: n, name: n.DisplayName(), plain: o.Plain || o.Line}
	if o.Line {
		return u.lines()
	}
	m := &model{console: u, animate: !o.Still && !o.Plain, height: 24, width: 80}
	if l.choice == 5 || l.choice == 1 && len(n.Chats()) > 0 {
		m.easy = &guidedUI{stage: chatting}
		m.showContacts()
	} else if cfg.Guided {
		m.easy = &guidedUI{}
	} else {
		m.add(u.welcome())
		m.add("/help  /friends  /local  /exit")
	}
	if l.target != "" && n.SelectPeer(l.target) {
		m.contactPage = contactThread
		m.refreshInbox()
		m.bindDraft(n, l.target)
	}
	m.stop = make(chan struct{})
	defer close(m.stop)
	defer m.stopAI()
	err = o.show(m)
	m.flushDraft()
	if m.lock {
		if o.session != nil {
			err = errors.Join(err, o.session.Close())
		} else if l.background != nil && l.background != n {
			err = errors.Join(err, l.background.Shutdown())
		}
		if o.session == nil || cfg.Simulation {
			err = errors.Join(err, n.Shutdown())
		}
		l.background = nil
	}
	l.back = m.back
	return err
}

func (u *console) lines() error {
	fmt.Println(u.welcome())
	input := make(chan string)
	done := make(chan struct{})
	defer close(done)
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	go func() {
		defer close(input)
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			select {
			case input <- scan.Text():
			case <-done:
				return
			}
		}
	}()
	for {
		select {
		case <-timer.C:
			if u.idle.expired(time.Now()) {
				return nil
			}
		case line, ok := <-input:
			if u.idle.event(tea.KeyPressMsg{}) {
				return nil
			}
			if !ok || line == "/exit" || line == "/quit" {
				return nil
			}
			fmt.Println(u.command(line))
		case e := <-u.Events():
			fmt.Println(u.format(e))
		}
	}
}

type model struct {
	draft        draftState
	shown        []chat.DirectRow
	shownPeer    string
	cancelAI     context.CancelFunc
	aiJob        context.Context
	blurred      bool
	stop         chan struct{}
	transcript   string
	revision     uint64
	nextExpiry   int64
	contactPage  contactPage
	contactIndex int
	picker       *launch
	fromBrowse   bool
	pathMode     bool
	overlay      string
	easy         *guidedUI
	back, lock   bool
	*console
	animate        bool
	height, width  int
	history        []string
	input          []rune
	pos, highlight int
	overflow       bool
}

func (m *model) add(s string) {
	if s == "" {
		return
	}
	m.history = append(m.history, strings.Split(s, "\n")...)
	if len(m.history) > 120 {
		m.history = m.history[len(m.history)-120:]
	}
}

func (m *model) wait() tea.Msg {
	select {
	case e := <-m.Events():
		return e
	case <-m.stop:
		return nil
	case <-m.Done():
		return nil
	}
}

type tick struct{}

func (m *model) timer() tea.Cmd {
	if !m.animate {
		return nil
	}
	delay := 4 * time.Second
	if m.blink {
		delay = 180 * time.Millisecond
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return tick{} })
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.wait, m.timer(), pulse())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.lock || m.console != nil && m.idle.event(msg) {
		m.lock = true
		return m, tea.Quit
	}
	if m.console != nil && m.Client != nil && m.Persistent() && (m.easy == nil || m.easy.stage == chatting) && m.picker == nil {
		scope := m.Focus()
		changed := scope != m.draft.scope
		m.bindDraft(m.Client, scope)
		if key, ok := msg.(tea.KeyPressMsg); ok && changed && key.Code == tea.KeyEnter && m.draft.text != "" {
			return m, nil
		}
		if m.draftKey(msg) {
			return m, nil
		}
		if !m.pathMode {
			defer func() {
				if next := m.Focus(); next != scope {
					m.bindDraft(m.Client, next)
				} else {
					m.captureDraft()
				}
			}()
		}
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
		m.finishAI(v, m.Focus())
	case refresh:
		m.readVisible()
		m.refreshInbox()
		if m.easy == nil || m.easy.stage == chatting {
			return m, pulse()
		}
		m.scan(time.Time(v))
		if m.easy.stage != ended || m.idle != nil && m.idle.interval > 0 {
			return m, pulse()
		}
		return m, nil
	case tick:
		if m.easy != nil && m.easy.stage == chatting {
			m.blink = false
			return m, nil
		}
		m.blink = !m.blink
		return m, m.timer()
	case chat.Event:
		if m.Persistent() {
			m.refreshInbox()
			if m.easy != nil && m.easy.stage != chatting {
				m.scan(time.Now())
			} else if v.Kind == chat.Notice || m.easy == nil && v.From == "" {
				m.add(v.Text)
			}
			return m, m.wait
		}
		if m.easy != nil && v.From != "" {
			if _, ok := m.Sender(v.From, v.Color); ok {
				m.add("  " + messageText(m.plain, v.Color, chat.Nickname(v.From)+" > "+v.Text))
			}
		} else if m.easy == nil {
			m.add(m.format(v))
		} else if v.Kind == chat.Disconnected {
			m.easy.stage = ended

		} else {
			m.scan(time.Now())
		}
		return m, m.wait
	case tea.PasteMsg:
		if m.picker != nil {
			return m, nil
		}
		if m.easy == nil || m.easy.stage == chatting {
			m.insert(strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(v.Content))
		}
	case tea.KeyPressMsg:
		if v.String() == "ctrl+c" || v.String() == "ctrl+d" {
			return m, tea.Quit
		}
		if m.picker != nil {
			m.adapterKey(v)
			return m, nil
		}
		if m.easy == nil || m.easy.stage == chatting {
			if m.pathMode {
				return m, m.pathKey(v, m.Transfers())
			}
			if m.easy != nil && m.Persistent() && m.contactsKey(v) {
				return m, nil
			}
			if name, handled := m.slash(v, m.actions()); handled {
				if name == "/wifi" && m.easy != nil && m.Persistent() {
					m.openWiFi()
					return m, nil
				}
				if result, ok := m.custom(name); ok {
					m.overlay = result
					return m, nil
				}
				if m.Persistent() && (name == "/ai" || strings.HasPrefix(name, "/ai ")) {
					return m, m.askAI(name, m.Focus(), m.Client)
				}
				if m.inboxCommand(name) {
					return m, nil
				}
				if cmd, ok := m.fileCommand(m.Transfers(), name); ok {
					return m, cmd
				}
				switch name {
				case "":
					return m, nil
				case "/lock":
					if m.Persistent() {
						m.lock = true
						m.back = true
						return m, tea.Quit
					}
					return m, nil
				case "/home":
					m.back = true
					return m, tea.Quit
				case "/exit", "/quit":
					return m, tea.Quit
				case "/help":
					if m.easy == nil {
						m.overlay = help
					} else {
						m.overlay = "  /home Go home    /quit Quit    // Send a slash\n" + replyHelp + "\n" + searchHelp + "\n" + notifyHelp
						if m.Persistent() {
							m.overlay += "\n" + chat.RelayHelp + "\n" + privateHelp
						}
					}
				default:
					if m.easy == nil {
						m.add(m.command(name))
					} else {
						m.add("  Unknown command. Type / for commands.")
					}
				}
				return m, nil
			}
		}
		if v.Code == tea.KeyEsc && (m.easy == nil || m.easy.stage == chatting) {
			if m.dismiss(m.Transfers()) {
				return m, nil
			}
			if m.backFromContact() {
				return m, nil
			}
			m.back = true
			return m, tea.Quit
		}
		if m.easy != nil && m.easy.stage != chatting {
			return m, m.choose(v, time.Now())
		}
		switch v.Code {
		case tea.KeyEnter:
			line := string(m.input)
			m.pos = 0
			m.input = nil
			if m.overflow {
				m.overflow = false
				m.add("Input rejected. Max 4096 bytes")
				break
			}
			if m.Persistent() {
				m.history = nil
				m.overlay = ""
				if err := m.SendTo(m.draft.scope, unescape(line)); err != "" {
					m.add(err)
					if m.draft.scope != "" {
						m.insert(line)
					}
				}
				m.refreshInbox()
			} else if m.easy != nil {
				line = unescape(line)
				if strings.TrimSpace(line) == "" {
					break
				}
				line = named(m.name, line)
				switch m.Send(line) {
				case "":
					m.add("  " + messageText(m.plain, m.Snapshot().Color, "Me > "+line))
				case "Queue full":
					m.add("Send queue full. Try again shortly.")
				case "Invalid text":
					m.add("Use printable text up to 4096 bytes including your name.")
				default:
					m.add("Disconnected. Return home.")
				}
			} else {
				m.add(m.command(line))
			}
		default:
			m.edit(v)
		}
	}
	return m, nil
}

func (m *model) View() tea.View {
	if m.lock {
		return screen("Locked.", false)
	}
	if m.picker != nil {
		view := *m.picker
		view.width, view.height = m.width, m.height
		return view.View()
	}
	if m.easy != nil && m.contactPage == contactList {
		return m.contactsView()
	}
	if m.easy != nil && m.easy.stage != chatting {
		return screen(m.panel(), m.easy.stage == browse)
	}
	state := m.idle.tr("offline", "离线")
	if s := m.Current(); s != nil {
		state = m.idle.tr("online #", "在线 #") + suffix(s.ID)
	}
	title := "ChatCli  " + m.doll(m.Snapshot().Color) + "  " + state + "  |  " + m.mode() + "  /help"
	if m.Client != nil && m.Persistent() {
		if id := m.Focus(); id != "" && m.Current() == nil {
			state += " #" + suffix(id)
		}
		if m.contactPage == contactThread {
			id := m.Focus()
			for _, p := range m.list {
				if p.ID == id {
					state = ansi.Truncate(p.Name, max(4, m.width-23), "...") + "  " + state
					break
				}
			}
		}
		title = state + "   " + inboxStatus(m.Client)
	} else if m.easy != nil {
		title = "  " + m.doll(m.easy.selected.Color) + "  " + chat.Nickname(m.easy.selected.ID) + "    " + paint(m.plain, sky, "Connected")
	}
	width := max(1, m.width-1)
	rows := strings.Split(ansi.Hardwrap(m.transcript+"\n"+strings.Join(m.history, "\n"), width, true), "\n")
	status := m.idle.tr("Esc Back   Enter to send   // Send a slash   F6 Draft", "Esc 返回   Enter 发送   // 发送斜杠   F6 暂存或恢复草稿")
	if m.easy != nil && m.Persistent() && !m.LAN() {
		status = m.idle.tr("Esc Back   F2 Enable Wi-Fi   Local only - messages queue until connected", "Esc 返回   F2 启用无线网络   消息将在连接后发送   F6 草稿")
		if note := m.RelayHint(); note != "" {
			status = "Esc Back   F2 Enable Wi-Fi   " + note
		}
	} else if m.WiFiPaused() {
		status = "Esc Back   Wi-Fi paused. /home then /lock to reset."
	}
	return m.commandView(title, m.fileRows(rows, m.Transfers()), m.actions(), status)
}
func (m *model) insert(text string) {
	if !textsafe.Printable(text, network.MaxText) || len(string(m.input))+len(text) > network.MaxText {
		m.overflow = true
		return
	}
	m.highlight = 0
	r := []rune(text)
	m.input = slices.Insert(m.input, m.pos, r...)
	m.pos += len(r)
}
func screen(body string, caret bool) tea.View {
	v := tea.NewView(body)
	v.AltScreen = true
	v.ReportFocus = true
	if caret {
		last := body[strings.LastIndex(body, "\n")+1:]
		v.Cursor = tea.NewCursor(ansi.StringWidth(last), strings.Count(body, "\n"))
		v.Cursor.Shape = tea.CursorBar
	}
	return v
}
func compose(m *model, title string, rows []string, prompt string) tea.View {
	width := max(1, m.width-1)
	h := max(1, m.height)
	if width <= ansi.StringWidth(prompt) {
		prompt = ""
	}
	budget := width - ansi.StringWidth(prompt)
	left := string(m.input[:m.pos])
	if ansi.StringWidth(left) > budget {
		cut := ansi.StringWidth(left) - budget
		full := left
		left = ansi.TruncateLeft(full, cut, "")
		// A wide glyph straddling the left edge must be skipped as a whole.
		if ansi.StringWidth(left) > budget {
			left = ansi.TruncateLeft(full, cut+1, "")
		}
	}
	right := ansi.Truncate(string(m.input[m.pos:]), max(0, budget-ansi.StringWidth(left)), "")
	lines := make([]string, h)
	if h > 1 {
		lines[0] = ansi.Truncate(title, width, "")
	}
	bottom := h - 1
	if h >= 5 {
		bottom--
		lines[bottom] = rule(m.plain, m.width)
	}
	top := 1
	if h >= 8 {
		top = 2
	}
	count := min(len(rows), max(0, bottom-top))
	if count > 0 {
		copy(lines[top:bottom], rows[len(rows)-count:])
	}
	lines[h-1] = prompt + left + right
	v := screen(strings.Join(lines, "\n"), true)
	v.Cursor.X = ansi.StringWidth(prompt + left)
	return v
}

func (m *model) edit(v tea.KeyPressMsg) {
	if v.String() == "ctrl+u" {
		m.input = nil
		m.pos = 0
		m.overflow = false
		return
	}
	switch v.Code {
	case tea.KeyLeft:
		m.pos = max(0, m.pos-1)
	case tea.KeyRight:
		m.pos = min(len(m.input), m.pos+1)
	case tea.KeyHome:
		m.pos = 0
	case tea.KeyEnd:
		m.pos = len(m.input)
	case tea.KeyBackspace:
		if m.pos > 0 {
			m.input = append(m.input[:m.pos-1], m.input[m.pos:]...)
			m.pos--
		}
	case tea.KeyDelete:
		if m.pos < len(m.input) {
			m.input = append(m.input[:m.pos], m.input[m.pos+1:]...)
		}
	default:
		if v.Text != "" {
			m.insert(v.Text)
		}
	}
}
