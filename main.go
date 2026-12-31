package main

import (
	"bufio"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
)

func main() {
	if err := start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func start() error {
	base, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("no config directory")
	}
	dir := flag.String("dir", filepath.Join(base, "ChatCli"), "private device directory")
	lan := flag.String("lan", "", "bind this private IPv4 and enable LAN")
	port := flag.Int("port", 0, "TCP port (default random)")
	plain := flag.Bool("plain", os.Getenv("NO_COLOR") != "" || runtime.GOOS == "windows" && os.Getenv("WT_SESSION") == "", "ASCII without color")
	still := flag.Bool("still", false, "disable blinking")
	line := flag.Bool("line", false, "simple streaming console")
	advanced := flag.Bool("advanced", false, "open manual command console")
	flag.Parse()
	if *advanced || *line || *lan != "" {
		return run(*dir, *lan, *port, *plain, *still, *line, &launch{choice: 3})
	}
	for {
		l := &launch{}
		if _, err := tea.NewProgram(l, tea.WithAltScreen()).Run(); err != nil {
			return err
		}
		if l.choice == 0 {
			return nil
		}
		selected := ""
		if l.choice == 1 {
			selected = l.selected.ip.String()
		}
		if err := run(*dir, selected, *port, *plain, *still, false, l); err != nil {
			return err
		}
		if !l.back {
			return nil
		}
	}
}
func run(dir, lan string, port int, plain, still, line bool, l *launch) error {
	guided := l.choice != 3
	ip := "127.0.0.1"
	if lan != "" {
		a := net.ParseIP(lan)
		if !private4(a) {
			return fmt.Errorf("use a local private IPv4 address")
		}
		ip = a.String()
	}
	load := openBook
	if l.choice == 2 {
		load = func(string) (*book, crypto.PrivKey, error) { return simulationBook() }
	}
	b, key, err := load(dir)
	if err != nil {
		return fmt.Errorf("cannot open identity or profile")
	}
	transport, err := noise.New(noise.ID, key, nil)
	if err != nil {
		return fmt.Errorf("Noise initialization failed")
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", ip, port))
	if err != nil {
		return fmt.Errorf("cannot bind %s:%d, check local IPv4 and port", ip, port)
	}
	n := &node{guided: guided, book: b, secure: transport, ln: ln, port: port, lan: lan != "", events: make(chan event, 32), slots: make(chan struct{}, 5), done: make(chan struct{})}
	defer n.stop()
	go n.accept(ln, n.lan)
	u := &console{node: n, plain: plain || line}
	if line {
		return u.lines()
	}
	m := &model{console: u, animate: !still && !plain, height: 24, width: 80}
	if guided {
		r, e := discover(n, l.selected)
		if e != nil {
			return fmt.Errorf("无法启动附近发现，请检查所选网卡和端口，或选择高级模式。%w", e)
		}
		defer r.close()
		m.easy = &guidedUI{radar: r}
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
		case e := <-u.events:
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
	case e := <-m.events:
		return e
	case <-m.done:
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
		if m.easy.stage < chatting || m.easy.stage == remove {
			return m, pulse()
		}
		return m, nil
	case tick:
		m.blink = !m.blink
		return m, m.timer()
	case event:
		if m.easy == nil || v.from != "" {
			m.add(m.format(v))
		} else if strings.HasPrefix(v.text, "Disconnected ") {
			m.easy.stage = ended
			m.easy.close()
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
			m.add(m.command(line))
		case tea.KeySpace, tea.KeyRunes:
			r := v.Runes
			if v.Type == tea.KeySpace {
				r = []rune{' '}
			}
			if len(m.input)+len(r) > maxText {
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
	if s := m.current(); s != nil {
		state = "online #" + suffix(s.id)
	}
	title := "ChatCli  " + m.doll(m.snapshot().Color) + "  " + state + "  |  " + m.mode() + "  /help"
	if m.easy != nil {
		title = "ChatCli  " + m.doll(m.snapshot().Color) + "  已连接 " + nickname(m.easy.selected.id) + "   Esc 返回首页"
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
