package desktop

import (
	"context"
	"net"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestDisplayBoundsAndDisconnect(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	d := &display{ctx: ctx, cancel: cancel, conn: server, events: make(chan tea.Msg, 1)}
	go d.read()
	if err := send(client, input{Size: &tea.WindowSizeMsg{Width: 800, Height: -1}}); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-d.events:
		if size, ok := event.(tea.WindowSizeMsg); !ok || size.Width != 600 || size.Height != 1 {
			t.Fatal(event)
		}
	case <-ctx.Done():
		t.Fatal("missing window event")
	}
	client.Close()
	<-ctx.Done()
	if ctx.Err() != context.Canceled {
		t.Fatal("reader did not signal detach")
	}
}

func TestTerminalExitStatus(t *testing.T) {
	for _, status := range []string{"detached", "Session closed. Check storage and restart."} {
		term := &terminal{}
		_, cmd := term.Update(response{Status: status})
		if cmd == nil || (term.err == nil) != (status == "detached") {
			t.Fatal(status, term.err)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("terminal did not quit")
		}
	}
}
