package desktop

import (
	"context"
	"errors"
	"io"
	"net"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/ui"
	"github.com/charmbracelet/colorprofile"
)

// One input reader survives Bubble Tea page changes. Only the foreground
// process handles terminal modes, IME events, window dimensions and rendering.
type display struct {
	ctx    context.Context
	cancel context.CancelFunc
	conn   net.Conn
	events chan tea.Msg
	size   tea.WindowSizeMsg
}

func (d *display) read() {
	defer d.cancel()
	for {
		var in input
		if recv(d.conn, &in, 128<<10) != nil {
			return
		}
		var msg tea.Msg
		switch {
		case in.Blurred != nil:
			msg = tea.FocusMsg{}
			if *in.Blurred {
				msg = tea.BlurMsg{}
			}
		case in.Size != nil:
			in.Size.Width = min(600, max(1, in.Size.Width))
			in.Size.Height = min(200, max(1, in.Size.Height))
			msg = *in.Size
		case in.Key != nil:
			msg = *in.Key
		case in.Paste != nil:
			msg = *in.Paste
		default:
			return
		}
		select {
		case d.events <- msg:
		case <-d.ctx.Done():
			return
		}
	}
}

// Bell events share the display queue so only the renderer writes frames.
type bell struct{}

func (d *display) ring(ctx context.Context) error {
	select {
	case d.events <- bell{}:
		return nil
	case <-d.ctx.Done():
		return d.ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

type page struct {
	tea.Model
	d     *display
	ready bool
	last  response
}

func (p *page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(bell); ok {
		if send(p.d.conn, response{Bell: true}) != nil {
			p.d.cancel()
		}
		return p, nil
	}
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		p.ready = true
	}
	var cmd tea.Cmd
	p.Model, cmd = p.Model.Update(msg)
	return p, cmd
}
func (p *page) View() tea.View {
	if !p.ready {
		return tea.View{}
	}
	v := p.Model.View()
	r := response{Screen: v.Content, Cursor: v.Cursor}
	if p.last.Screen != r.Screen || !sameCursor(p.last.Cursor, r.Cursor) {
		if send(p.d.conn, r) != nil {
			p.d.cancel()
		}
		p.last = r
	}
	return tea.View{}
}
func sameCursor(a, b *tea.Cursor) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Position == b.Position && a.Shape == b.Shape && a.Blink == b.Blink
}
func (d *display) show(m tea.Model) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	p := tea.NewProgram(&page{Model: m, d: d}, tea.WithContext(d.ctx), tea.WithoutSignalHandler(), tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithWindowSize(d.size.Width, d.size.Height))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	for {
		select {
		case err := <-done:
			return err
		case msg := <-d.events:
			if size, ok := msg.(tea.WindowSizeMsg); ok {
				d.size = size
			}
			p.Send(msg)
		}
	}
}
func attach(ctx context.Context, s *ui.Session, c net.Conn, dir string, r request) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d := &display{ctx: ctx, cancel: cancel, conn: c, events: make(chan tea.Msg, 32), size: tea.WindowSizeMsg{Width: 80, Height: 24}}
	go d.read()
	err := s.Attach(ui.Options{Bell: d.ring, Dir: dir, Plain: r.Plain, Still: r.Still}, d.show)
	if err == nil || ctx.Err() != nil {
		send(c, response{Status: "detached"})
	} else {
		send(c, response{Status: "Session closed. Check storage and restart."})
	}
}

type terminal struct {
	c    net.Conn
	view tea.View
	err  error
}

func (t *terminal) Init() tea.Cmd { return t.read }
func (t *terminal) read() tea.Msg {
	var r response
	if err := recv(t.c, &r, maxFrame); err != nil {
		return err
	}
	return r
}
func (t *terminal) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var event input
	switch m := msg.(type) {
	case tea.BlurMsg, tea.FocusMsg:
		_, blurred := msg.(tea.BlurMsg)
		event.Blurred = &blurred
	case tea.WindowSizeMsg:
		event.Size = &m
	case tea.PasteMsg:
		if len(m.Content) > 16384 {
			m.Content = "\x00"
		}
		event.Paste = &m
	case tea.KeyPressMsg:
		event.Key = &m
	case error:
		t.err = m
		return t, tea.Quit
	case response:
		if m.Status != "" {
			if m.Status != "detached" {
				t.err = errors.New(m.Status)
			}
			return t, tea.Quit
		}
		if m.Bell {
			return t, tea.Batch(tea.Raw("\a"), t.read)
		}
		t.view = tea.NewView(m.Screen)
		t.view.AltScreen = true
		t.view.ReportFocus = true
		t.view.Cursor = m.Cursor
		return t, t.read
	default:
		return t, nil
	}
	if t.err = send(t.c, event); t.err != nil {
		return t, tea.Quit
	}
	return t, nil
}
func (t *terminal) View() tea.View { return t.view }
func render(c net.Conn, plain bool) error {
	c.SetReadDeadline(time.Time{})
	profile := colorprofile.ANSI256
	if plain {
		profile = colorprofile.ASCII
	}
	t := &terminal{c: c}
	_, err := tea.NewProgram(t, tea.WithColorProfile(profile)).Run()
	if err != nil {
		return err
	}
	return t.err
}
