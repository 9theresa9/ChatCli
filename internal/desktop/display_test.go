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
	term := &terminal{c: client}
	for _, event := range []tea.Msg{tea.BlurMsg{}, tea.FocusMsg{}} {
		term.Update(event)
		select {
		case got := <-d.events:
			if got != event {
				t.Fatal("focus event", got)
			}
		case <-ctx.Done():
			t.Fatal("missing focus event")
		}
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

func TestTerminalBellFrame(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	d := &display{ctx: ctx, cancel: cancel, conn: server, events: make(chan tea.Msg, 1)}
	if err := d.ring(ctx); err != nil {
		t.Fatal(err)
	}
	p := &page{d: d, last: response{Screen: "sensitive chat"}}
	done := make(chan struct{})
	go func() { defer close(done); p.Update(<-d.events) }()
	client.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r response
	if err := recv(client, &r, 1024); err != nil || r != (response{Bell: true}) {
		t.Fatal("unexpected bell frame", err)
	}
	<-done
	term := &terminal{view: tea.NewView("unchanged")}
	_, cmd := term.Update(r)
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 || batch[0]().(tea.RawMsg).Msg != "\a" || term.view.Content != "unchanged" {
		t.Fatal("terminal bell")
	}
}
