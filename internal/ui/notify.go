package ui

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
)

const notifyHelp = "/notify [off|bell|desktop]"

// Notifier has no message argument. Implementations must respect cancellation.
type Notifier func(context.Context) error

type alerts struct {
	mu            sync.Mutex
	mode          string
	next          time.Time
	bell, desktop Notifier
}

func (o *Options) initAlerts() error {
	if o.Extensions == nil {
		o.Extensions = &extension.Registry{}
	}
	if o.Desktop == nil {
		o.Desktop = desktopNotice
	}
	o.alerts = &alerts{mode: "off", desktop: o.Desktop}
	if o.idle != nil {
		if err := o.idle.load(o.Dir, o.alerts); err != nil {
			return err
		}
	}
	return o.Extensions.OnMessage(o.alerts.receive)
}

func terminalBell(context.Context) error {
	_, err := os.Stdout.WriteString("\a")
	return err
}

func (a *alerts) attach(bell Notifier) {
	a.mu.Lock()
	a.bell = bell
	a.mu.Unlock()
}

func (a *alerts) command(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 || fields[0] != "/notify" {
		return "", false
	}
	if a == nil || len(fields) > 2 {
		return notifyHelp, true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(fields) == 2 {
		switch fields[1] {
		case "off", "bell", "desktop":
			if a.mode != fields[1] {
				a.mode = fields[1]
				a.next = time.Now()
			}
		default:
			return notifyHelp, true
		}
	}
	return "Notifications: " + a.mode, true
}

// The registry isolates failures and enforces the deadline. Reserve the
// cooldown before invoking the OS, including on failed attempts.
func (a *alerts) receive(ctx context.Context, m extension.Message) error {
	if m.Muted || m.Outgoing || ctx.Err() != nil {
		return nil
	}
	a.mu.Lock()
	var send Notifier
	switch a.mode {
	case "bell":
		send = a.bell
	case "desktop":
		send = a.desktop
	}
	if send == nil || m.At.Before(a.next) {
		a.mu.Unlock()
		return nil
	}
	a.next = time.Now().Add(5 * time.Second)
	a.mu.Unlock()
	return send(ctx)
}
