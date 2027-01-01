package desktop

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// Exercise the authorized Linux handler over private anonymous pipes.
func requestService(t *testing.T, s *service, action string) (*pipe, <-chan struct{}) {
	t.Helper()
	in, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read, out, err := os.Pipe()
	if err != nil {
		in.Close()
		write.Close()
		t.Fatal(err)
	}
	server, client := &pipe{in, out}, &pipe{read, write}
	t.Cleanup(func() { client.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer server.Close()
		s.handle(server)
	}()
	if err := send(client, request{Action: action, Plain: true, Still: true}); err != nil {
		t.Fatal(err)
	}
	return client, done
}

func checkStatus(t *testing.T, c *pipe, want string) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var r response
	if err := recv(c, &r, maxFrame); err != nil || r.Status != want {
		t.Fatalf("want %q, got %q, err %v", want, r.Status, err)
	}
}

func TestServiceLeaseReleasedOnDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &service{dir: t.TempDir(), ctx: ctx, cancel: cancel}
	first, released := requestService(t, s, "attach")
	checkStatus(t, first, "attached")
	other, _ := requestService(t, s, "attach")
	checkStatus(t, other, "Another terminal is attached.")
	first.Close()
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("lease retained after disconnect")
	}
	next, done := requestService(t, s, "attach")
	checkStatus(t, next, "attached")
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("display did not exit after cancellation")
	}
	if !s.lease.TryLock() {
		t.Fatal("lease retained on shutdown")
	}
	s.lease.Unlock()
}

func TestServiceStopWaitsForHistory(t *testing.T) {
	for _, failure := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		s := &service{ctx: ctx, cancel: cancel, done: make(chan struct{})}
		c, done := requestService(t, s, "stop")
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("stop did not cancel service")
		}
		select {
		case <-done:
			t.Fatal("acknowledged stop before history closed")
		default:
		}
		want := "stopped"
		if failure {
			want = "History close failed. Check storage."
			s.closeErr = errors.New("test close failure")
		}
		close(s.done)
		checkStatus(t, c, want)
		cancel()
	}
}
