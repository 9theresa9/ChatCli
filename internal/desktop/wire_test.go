package desktop

import (
	"net"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestBoundedFrames(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go func() {
		defer a.Close()
		send(a, response{Screen: "你好", Cursor: tea.NewCursor(5, 9)})
		a.Write([]byte{255, 255, 255, 255})
	}()
	var r response
	if e := recv(b, &r, maxFrame); e != nil || r.Screen != "你好" || r.Cursor == nil || r.Cursor.X != 5 || r.Cursor.Y != 9 {
		t.Fatal(r, e)
	}
	if recv(b, &r, maxFrame) == nil {
		t.Fatal("unbounded frame")
	}
}
