package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"github.com/charmbracelet/x/ansi"
	"path/filepath"
	"strconv"
	"strings"
)

// A path prompt consumes all editor input, including leading slashes. A path
// can never become a message, even on overflow or when a peer disconnects.
func (m *model) pathKey(k tea.KeyPressMsg, files *transfer.Hub) tea.Cmd {
	var cmd tea.Cmd
	switch k.Code {
	case tea.KeyEsc:
	case tea.KeyEnter:
		if m.overflow {
			m.overlay = "Invalid path"
		} else {
			cmd = m.prepare(files, string(m.input))
		}
	default:
		m.edit(k)
		return nil
	}
	m.pathMode = false
	m.clearDraft()
	return cmd
}

type fileRead struct{}

func (m *model) prepare(files *transfer.Hub, path string) tea.Cmd {
	m.overlay = ""
	if m.console != nil && m.hosted && !filepath.IsAbs(strings.Trim(strings.TrimSpace(path), "\"'")) {
		m.overlay = "Use an absolute file path in background mode."
		return nil
	}
	work, err := files.Prepare(path)
	if err != nil {
		m.overlay = err.Error()
		return nil
	}
	return func() tea.Msg { work(); return fileRead{} }
}
func (m *model) fileCommand(files *transfer.Hub, line string) (tea.Cmd, bool) {
	cmd, arg, _ := strings.Cut(line, " ")
	if files == nil {
		return nil, false
	}
	switch cmd {
	case "/filelimit", "/fileexpiry":
		m.overlay = files.Policy(cmd, arg)
	case "/folder":
		work, err := files.PrepareFolder(arg)
		if err != nil {
			m.overlay = err.Error()
			return nil, true
		}
		m.overlay = ""
		return func() tea.Msg { work(); return fileRead{} }, true
	case "/queue":
		m.overlay = files.Queue()
	case "/deletefile":
		m.overlay = files.Delete(arg)
	case "/paste":
		if arg != "" {
			m.overlay = "Use /paste to preview a clipboard image."
			return nil, true
		}
		work, err := files.PreparePNG(clipboardImage)
		if err != nil {
			m.overlay = err.Error()
			return nil, true
		}
		m.overlay = ""
		return func() tea.Msg { work(); return fileRead{} }, true
	case "/send":
		if strings.HasPrefix(strings.TrimSpace(arg), "--") {
			m.overlay = commandHelp[cmd]
			return nil, true
		}
		if strings.TrimSpace(arg) == "" {
			m.pathMode = true
			m.overlay = ""
		} else {
			return m.prepare(files, arg), true
		}
	case "/confirm":
		m.overlay = ""
		if arg == "" {
			if err := files.Confirm(); err != nil {
				m.overlay = err.Error()
			}
		} else if arg == "all" {
			if err := files.ConfirmAll(); err != nil {
				m.overlay = err.Error()
			}
		} else {
			m.overlay = "Use /confirm or /confirm all (room members)."
		}
	case "/cancel":
		m.overlay = ""
		if arg == "" {
			files.Cancel()
		} else if n, err := strconv.Atoi(strings.TrimSpace(arg)); err != nil || n < 1 {
			m.overlay = "Use /cancel N from /queue."
		} else if err := files.CancelQueued(n); err != nil {
			m.overlay = err.Error()
		} else {
			m.overlay = "Local queue entry cancelled. A relayed copy may still arrive."
		}
	case "/accept", "/decline":
		n, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || n < 1 {
			m.overlay = "Include the number shown in the file invitation."
		} else {
			files.Answer(n, cmd == "/accept")
			m.overlay = ""
		}
	case "/view", "/files", "/export":
		m.overlay = files.Catalog(cmd, arg, m.plain)
	default:
		return nil, false
	}
	return nil, true
}
func (m *model) fileRows(rows []string, files *transfer.Hub) []string {
	if files == nil {
		return rows
	}
	for _, s := range []string{m.overlay, files.Status()} {
		if s != "" {
			rows = append(rows, strings.Split(ansi.Hardwrap(s, max(1, m.width-1), true), "\n")...)
		}
	}
	return rows
}

// Dismiss only the top local layer. Never reject a peer's offer or cancel
// an already confirmed transfer as a side effect of navigating back.
func (m *model) dismiss(files *transfer.Hub) bool {
	switch {
	case len(m.input) > 0 || m.overflow:
		m.clearDraft()
	case m.overlay != "":
		m.overlay = ""
	default:
		return files != nil && files.CancelPreview()
	}
	return true
}
