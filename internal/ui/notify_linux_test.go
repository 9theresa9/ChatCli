package ui

import (
	"slices"
	"strings"
	"testing"
)

func TestNotificationCommandPrivacy(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/tmp/example;unixexec:path=untrusted")
	t.Setenv("LD_PRELOAD", "untrusted")
	t.Setenv("CHAT_SECRET", "quoted private text")
	const path = "/usr/bin/notify-send"
	cmd := notificationCommand(t.Context(), path)
	if cmd.Path != path || !slices.Equal(cmd.Args, []string{path, "ChatCli", "New message"}) || cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		t.Fatal("unexpected notifier input or output")
	}
	env := strings.Join(cmd.Env, " ")
	if strings.Contains(env, "untrusted") || strings.Contains(env, "quoted private text") {
		t.Fatal("unsafe environment")
	}
}
