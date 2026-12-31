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
	flag.Parse()
	ip := "127.0.0.1"
	if *lan != "" {
		a := net.ParseIP(*lan)
		if !private4(a) {
			return fmt.Errorf("use a local private IPv4 address")
		}
		ip = a.String()
	}
	b, key, err := openBook(*dir)
	if err != nil {
		return fmt.Errorf("cannot open identity or profile")
	}
	transport, err := noise.New(noise.ID, key, nil)
	if err != nil {
		return fmt.Errorf("Noise initialization failed")
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", ip, *port))
	if err != nil {
		return fmt.Errorf("cannot bind %s:%d, check local IPv4 and port", ip, *port)
	}
	n := &node{book: b, secure: transport, ln: ln, port: *port, lan: *lan != "", events: make(chan event, 32), slots: make(chan struct{}, 5), done: make(chan struct{})}
	defer n.stop()
	go n.accept(ln, n.lan)
	u := &console{node: n, plain: *plain || *line}
	if *line {
		return u.lines()
	}
	m := &model{console: u, animate: !*still && !*plain, height: 24, width: 80}
	m.add(u.welcome())
	m.add("/help  /friends  /local  /exit")
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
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
func (m *model) Init() tea.Cmd { return tea.Batch(m.wait, m.timer()) }
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case tick:
		m.blink = !m.blink
		return m, m.timer()
	case event:
		m.add(m.format(v))
		return m, m.wait
	case tea.KeyMsg:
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
	state := "offline"
	if s := m.current(); s != nil {
		state = "online #" + suffix(s.id)
	}
	title := "ChatCli  " + m.doll(m.snapshot().Color) + "  " + state + "  |  " + m.mode() + "  /help"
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
