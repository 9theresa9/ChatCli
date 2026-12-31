package ui

import (
	"bufio"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"os"
	"strings"
	"time"
)

type Options struct {
	Dir, LAN                     string
	Port                         int
	Plain, Still, Line, Advanced bool
}

func Run(o Options) error {
	if o.Advanced || o.Line || o.LAN != "" {
		return run(o, &launch{choice: 3})
	}
	notice := ""
	for {
		l := &launch{notice: notice}
		notice = ""
		if _, err := tea.NewProgram(l, tea.WithAltScreen()).Run(); err != nil {
			return err
		}
		if l.choice == 0 {
			return nil
		}
		if err := run(o, l); err != nil {
			if l.choice == 1 || l.choice == 2 {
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
	cfg := chat.Config{Dir: o.Dir, LAN: o.LAN, Port: o.Port, Guided: l.choice != 3, Simulation: l.choice == 2, Adapter: l.selected}
	if l.choice == 1 {
		cfg.LAN = l.selected.IP.String()
	}
	n, err := chat.Open(cfg)
	if err != nil {
		return err
	}
	defer n.Close()
	u := &console{Client: n, plain: o.Plain || o.Line}
	if o.Line {
		return u.lines()
	}
	m := &model{console: u, animate: !o.Still && !o.Plain, height: 24, width: 80}
	if cfg.Guided {
		m.easy = &guidedUI{}
	} else {
		m.add(u.welcome())
		m.add("/help  /friends  /local  /exit")
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	l.back = m.back
	return err
}

func (u *console) lines() error {
	fmt.Println(u.welcome())
	input := make(chan string)
	go func() {
		defer close(input)
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			input <- scan.Text()
		}
	}()
	for {
		select {
		case line, ok := <-input:
			if !ok || line == "/exit" {
				return nil
			}
			fmt.Println(u.command(line))
		case e := <-u.Events():
			fmt.Println(u.format(e))
		}
	}
}

type model struct {
	easy *guidedUI
	back bool
	*console
	animate       bool
	height, width int
	history       []string
	input         []rune
	overflow      bool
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
	if m.easy != nil {
		return tea.Batch(m.wait, m.timer(), pulse())
	}
	return tea.Batch(m.wait, m.timer())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case refresh:
		m.scan(time.Time(v))
		if m.easy.stage != chatting && m.easy.stage != ended {
			return m, pulse()
		}
		return m, nil
	case tick:
		m.blink = !m.blink
		return m, m.timer()
	case chat.Event:
		if m.easy == nil || v.From != "" {
			m.add(m.format(v))
		} else if v.Kind == chat.Disconnected {
			m.easy.stage = ended

		} else {
			m.scan(time.Now())
		}
		return m, m.wait
	case tea.KeyMsg:
		if v.Type == tea.KeyCtrlC || v.Type == tea.KeyCtrlD {
			return m, tea.Quit
		}
		if m.easy != nil && (m.easy.stage != chatting || v.Type == tea.KeyEsc) {
			return m, m.choose(v, time.Now())
		}
		switch v.Type {
		case tea.KeyCtrlC, tea.KeyCtrlD:
			return m, tea.Quit
		case tea.KeyCtrlU:
			m.input = nil
			m.overflow = false
		case tea.KeyBackspace:
			if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
			}
		case tea.KeyEnter:
			line := string(m.input)
			m.input = nil
			if m.overflow {
				m.overflow = false
				m.add("Input rejected. Max 4096 bytes")
				break
			}
			if line == "/exit" {
				return m, tea.Quit
			}
			if m.easy != nil && strings.HasPrefix(strings.TrimSpace(line), "/") {
				m.add("按 Esc 返回首页，在高级模式中使用命令。")
				break
			}
			if m.easy != nil {
				if strings.TrimSpace(line) == "" {
					break
				}
				switch m.Send(line) {
				case "":
					m.add(m.doll(m.Snapshot().Color) + " 我 > " + line)
				case "Queue full":
					m.add("消息队列已满，请稍后重试。")
				case "Invalid text":
					m.add("请发送不超过 4096 字节的可显示文字。")
				default:
					m.add("连接已断开，请返回首页。")
				}
			} else {
				m.add(m.command(line))
			}
		case tea.KeySpace, tea.KeyRunes:
			r := v.Runes
			if v.Type == tea.KeySpace {
				r = []rune{' '}
			}
			if len(m.input)+len(r) > network.MaxText {
				m.overflow = true
			} else {
				m.input = append(m.input, r...)
			}
		}
	}
	return m, nil
}

func (m *model) View() string {
	if m.easy != nil && m.easy.stage != chatting {
		return m.panel()
	}
	state := "offline"
	if s := m.Current(); s != nil {
		state = "online #" + suffix(s.ID)
	}
	title := "ChatCli  " + m.doll(m.Snapshot().Color) + "  " + state + "  |  " + m.mode() + "  /help"
	if m.easy != nil {
		title = "ChatCli  " + m.doll(m.Snapshot().Color) + "  已连接 " + chat.Nickname(m.easy.selected.ID) + "   Esc 返回首页"
	}
	prompt := "> "
	if !m.plain {
		prompt = "❯ "
	}
	input := m.input
	if n := max(1, (m.width-6)/2); len(input) > n {
		input = input[len(input)-n:]
		prompt = ".. "
	}
	if m.overflow {
		prompt = "Too long! Ctrl+U "
	}
	width := max(1, m.width-1)
	rows := strings.Split(ansi.Hardwrap(strings.Join(m.history, "\n"), width, true), "\n")
	count := max(1, m.height-5)
	if len(rows) > count {
		rows = rows[len(rows)-count:]
	}
	return ansi.Truncate(title, width, "") + "\n\n" + strings.Join(rows, "\n") + "\n\n" + prompt + string(input) + "_"
}
