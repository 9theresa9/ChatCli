package ui

import (
	"bytes"
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/ansi"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// The non-interactive -line stream must not buffer past a passphrase.
func pipePass(dir string) ([]byte, error) {
	read := func(label string) ([]byte, error) {
		fmt.Println(label)
		b := make([]byte, 0, 513)
		for len(b) <= 512 {
			var ch [1]byte
			if _, e := os.Stdin.Read(ch[:]); e != nil {
				clear(b)
				return nil, e
			}
			if ch[0] == '\n' {
				return bytes.TrimSuffix(b, []byte{'\r'}), nil
			}
			b = append(b, ch[0])
		}
		clear(b)
		return nil, fmt.Errorf("Passphrase too long")
	}
	_, e := os.Lstat(filepath.Join(dir, "private.db"))
	fresh := os.IsNotExist(e)
	label := unlockLabel
	if fresh {
		label = setupLabel
	}
	b, e := read(label)
	if e != nil {
		clear(b)
		return nil, e
	}
	if fresh {
		other, e := read(repeatLabel)
		defer clear(other)
		if e != nil || !bytes.Equal(b, other) {
			clear(b)
			return nil, fmt.Errorf("Passphrases differ")
		}
	}
	return b, nil
}

const (
	setupLabel  = "Set private history passphrase (8+ characters). Lost passwords cannot be recovered."
	unlockLabel = "Unlock private history. Enter passphrase:"
	repeatLabel = "Repeat private passphrase:"
)

// Keep the same terminal reader while navigating. Only a completed passphrase
// crosses the boundary into run. Never give secret input to the slash editor.
type privatePrompt struct {
	choice       int
	fresh        bool
	input, first []byte
	invalid      bool
	note         string
}

func (a *launcher) askPass(choice int) {
	_, err := os.Lstat(filepath.Join(a.dir, "private.db"))
	a.password = &privatePrompt{choice: choice, fresh: os.IsNotExist(err), input: make([]byte, 0, 512)}
	a.choice = 0
}
func (p *privatePrompt) wipe() {
	clear(p.input[:cap(p.input)])
	clear(p.first)
	p.input = p.input[:0]
	p.first = nil
	p.invalid = false
	p.note = ""
}
func (p *privatePrompt) view(l *launch) tea.View {
	label := unlockLabel
	if p.first != nil {
		label = repeatLabel
	} else if p.fresh {
		label = setupLabel
	}
	if l.idle != nil && l.idle.language == "zh" {
		label = map[string]string{unlockLabel: "输入私聊历史口令解锁", repeatLabel: "再次输入口令", setupLabel: "设置私聊历史口令（至少 8 个字符）。丢失后无法找回。"}[label]
	}
	rows := strings.Split(ansi.Hardwrap(label, max(1, l.width-1), true), "\n")
	if l.hosted {
		rows = append(rows, strings.Split(ansi.Hardwrap("Private chat stays active after closing. /lock to lock. Run chatcli stop to shut down.", max(1, l.width-1), true), "\n")...)
	}
	if p.note != "" {
		rows = append(rows, p.note)
	}
	mask := []rune(strings.Repeat("*", utf8.RuneCount(p.input)))
	m := model{console: &console{plain: l.plain}, input: mask, pos: len(mask), width: l.width, height: l.height}
	return compose(&m, l.idle.tr("Private history   Esc Back", "私聊历史   Esc 返回"), rows, l.idle.tr("Passphrase > ", "口令 > "))
}
func (p *privatePrompt) insert(text string) {
	if text == "" {
		return
	}
	if !textsafe.Printable(text, 512) || len(p.input)+len(text) > 512 {
		p.invalid = true
		p.note = "Invalid input. Ctrl+U clears."
		return
	}
	p.input = append(p.input, text...)
}
func (a *launcher) passwordKey(msg tea.Msg) tea.Cmd {
	p := a.password
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = k.Width, k.Height
	case tea.PasteMsg:
		p.insert(k.Content)
	case tea.KeyPressMsg:
		switch k.String() {
		case "ctrl+c", "ctrl+d":
			p.wipe()
			return tea.Quit
		case "ctrl+u":
			clear(p.input)
			p.input = p.input[:0]
			p.invalid = false
			p.note = ""
			return nil
		}
		switch k.Code {
		case tea.KeyEsc:
			if a.resume != nil {
				p.wipe()
				return tea.Quit
			}
			repeat := p.first != nil
			p.wipe()
			if repeat {
				return nil
			}
			a.password = nil
			a.prompt = true
			return a.Init()
		case tea.KeyBackspace:
			_, n := utf8.DecodeLastRune(p.input)
			i := len(p.input) - n
			clear(p.input[i:])
			p.input = p.input[:i]
		case tea.KeyEnter:
			if p.invalid || utf8.RuneCount(p.input) < 8 {
				p.note = "Use 8+ chars. Ctrl+U clears."
				return nil
			}
			if p.fresh && p.first == nil {
				p.first = bytes.Clone(p.input)
				clear(p.input)
				p.input = p.input[:0]
				p.note = ""
				return nil
			}
			if p.fresh && !bytes.Equal(p.first, p.input) {
				p.wipe()
				p.note = "Passphrases differ. Retry."
				return nil
			}
			if a.resume != nil {
				ok := a.resume.Resume(p.input)
				p.wipe()
				if !ok {
					p.note = "Wrong passphrase. Esc detaches."
					return nil
				}
				a.choice = 5
				return tea.Quit
			}
			// Verify before run replaces the active client and releases its vault.
			if p.choice == 3 && a.background != nil && !a.background.Resume(p.input) {
				p.wipe()
				p.note = "Wrong passphrase. Private chat is still running."
				return nil
			}
			a.pass = bytes.Clone(p.input)
			a.choice = p.choice
			p.wipe()
			return tea.Quit
		default:
			p.insert(k.Text)
		}
	}
	return nil
}
