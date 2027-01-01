package ui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/9theresa9/ChatCli/internal/trustedexec"
)

func desktopNotice(ctx context.Context) error {
	path := trustedexec.LookPath("notify-send", "/usr/bin/notify-send")
	if path == "" {
		return errors.New("notify-send unavailable")
	}
	return notificationCommand(ctx, path).Run()
}

func notificationCommand(ctx context.Context, path string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, "ChatCli", "New message")
	// Do not inherit loader overrides, shell helpers or arbitrary bus transports.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR")}
	if bus := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); strings.HasPrefix(bus, "unix:") && !strings.Contains(bus, ";") {
		cmd.Env = append(cmd.Env, "DBUS_SESSION_BUS_ADDRESS="+bus)
	}
	return cmd
}
