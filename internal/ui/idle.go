package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Access belongs to the terminal event loop or to the desktop lease holder
// while detached. Network activity and redraws never extend the deadline.
type idleLock struct {
	dir, language string
	alerts        *alerts
	interval      time.Duration
	last          time.Time
}

func (p *idleLock) command(line string) (string, bool) {
	f := strings.Fields(line)
	if p != nil && len(f) > 0 && f[0] == "/lang" {
		if len(f) != 2 || (f[1] != "zh" && f[1] != "en") {
			return "/lang zh | /lang en", true
		}
		p.language = f[1]
		return p.tr("English · /settings save to remember", "中文 · /settings save 保存设置"), true
	}
	if len(f) > 0 && f[0] == "/settings" {
		return p.settings(f), true
	}
	if len(f) == 0 || f[0] != "/autolock" {
		return "", false
	}
	const usage = "Use /autolock 1..1440 (minutes) or /autolock 0 to disable."
	if p == nil || len(f) > 2 {
		return usage, true
	}
	if len(f) == 2 {
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 0 || n > 1440 {
			return usage, true
		}
		p.interval = time.Duration(n) * time.Minute
		p.last = time.Now()
	}
	if p.interval == 0 {
		return "Auto-lock off", true
	}
	return fmt.Sprintf("Auto-lock after %d idle minutes, including detached time.", p.interval/time.Minute), true
}

func (p *idleLock) expired(now time.Time) bool {
	if p == nil || p.interval == 0 || p.last.IsZero() || now.Sub(p.last) < p.interval {
		return false
	}
	p.last = time.Time{}
	return true
}
func (p *idleLock) event(msg tea.Msg) bool {
	if p == nil {
		return false
	}
	now := time.Now()
	if p.expired(now) {
		return true
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		p.last = now
	}
	return false
}

// LockIfIdle runs under the desktop service's exclusive session lease.
func (s *Session) LockIfIdle(now time.Time) error {
	if s.idle.expired(now) {
		return s.Close()
	}
	return nil
}

type idleTick struct{}

// Each launcher spans home, passphrase and room screens. Keep one alarm
// across page changes even when the current page has no redraw timer.
func (a *launcher) watchIdle(cmd tea.Cmd) tea.Cmd {
	if a.alarm || a.idle == nil || a.idle.interval == 0 {
		return cmd
	}
	a.alarm = true
	return tea.Batch(cmd, tea.Tick(time.Second, func(time.Time) tea.Msg { return idleTick{} }))
}

func (a *launcher) Init() tea.Cmd { return a.watchIdle(a.launch.Init()) }

func (p *idleLock) tr(en, zh string) string {
	if p != nil && p.language == "zh" {
		return zh
	}
	return en
}
