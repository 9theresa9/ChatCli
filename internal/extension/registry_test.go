package extension

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestCommands(t *testing.T) {
	var r Registry
	c := Command{"/echo", "Print arguments", func(ctx context.Context, args []string) (string, error) {
		if _, ok := ctx.Deadline(); !ok {
			return "", errors.New("missing deadline")
		}
		return strings.Join(args, " "), nil
	}}
	if err := r.Register(c); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/echo", "/quit", "/contacts", "/notify", "/send", "/help", "/reply", "/room", "/EXIT", "bad", "/bad arg"} {
		c.Name = name
		if r.Register(c) == nil {
			t.Fatal(name)
		}
	}
	if got, ok, err := r.Run(t.Context(), "/echo hello there"); got != "hello there" || !ok || err != nil {
		t.Fatal(got, ok, err)
	}
	for _, line := range []string{"", "hello", "//echo", "/echoes"} {
		if _, ok, _ := r.Run(t.Context(), line); ok {
			t.Fatal(line)
		}
	}
	c.Name = "/fail"
	c.Run = func(_ context.Context, args []string) (string, error) {
		switch args[0] {
		case "panic":
			panic("secret")
		case "unsafe":
			return "\x1b[31m", nil
		default:
			return "", errors.New("failed")
		}
	}
	if err := r.Register(c); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"panic", "unsafe", "error"} {
		if text, ok, err := r.Run(t.Context(), "/fail "+arg); !ok || err == nil || text != "" || strings.Contains(err.Error(), "secret") {
			t.Fatal(text, ok, err)
		}
	}
}

func TestExtensionDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var r Registry
		release := make(chan struct{})
		defer close(release)
		if err := r.Register(Command{"/slow", "Wait", func(context.Context, []string) (string, error) {
			<-release
			return "late", nil
		}}); err != nil {
			t.Fatal(err)
		}
		if text, _, err := r.Run(t.Context(), "/slow"); err != context.DeadlineExceeded || text != "" {
			t.Fatal(text, err)
		}
		if _, _, err := r.Run(t.Context(), "/slow"); err == nil || err == context.DeadlineExceeded {
			t.Fatal("unbounded retries")
		}
		var received atomic.Int32
		for _, h := range []Hook{
			func(context.Context, Message) error { panic("secret") },
			func(context.Context, Message) error { return errors.New("failure") },
			func(context.Context, Message) error { <-release; return nil },
			func(ctx context.Context, m Message) error {
				if m.ID == "peer" {
					received.Add(1)
				}
				return r.OnMessage(func(context.Context, Message) error { return nil })
			},
		} {
			if err := r.OnMessage(h); err != nil {
				t.Fatal(err)
			}
		}
		r.Publish(t.Context(), Message{ID: "peer"})
		synctest.Wait()
		if received.Load() != 1 || r.Failures() != 2 {
			t.Fatal("hook interference")
		}
		time.Sleep(timeout)
		synctest.Wait()
		if r.Failures() != 3 {
			t.Fatal("missing timeout")
		}
	})
}

func TestConcurrentRegistration(t *testing.T) {
	var r Registry
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			name := fmt.Sprintf("/c%d", i)
			if err := r.Register(Command{name, "Test", func(ctx context.Context, _ []string) (string, error) {
				r.Commands()
				return name, nil
			}}); err != nil {
				t.Error(err)
			}
			if err := r.OnMessage(func(context.Context, Message) error { return nil }); err != nil {
				t.Error(err)
			}
			r.Publish(t.Context(), Message{})
			if result, _, err := r.Run(t.Context(), name); result != name || err != nil {
				t.Error(name, err)
			}
		})
	}
	wg.Wait()
	if len(r.Commands()) != 20 {
		t.Fatal("lost registration")
	}
}

func TestHookSaturationAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var r Registry
		var slow, fast atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := r.OnMessage(func(ctx context.Context, _ Message) error {
			slow.Add(1)
			<-ctx.Done()
			return ctx.Err()
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.OnMessage(func(context.Context, Message) error {
			fast.Add(1)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			r.Publish(ctx, Message{})
			synctest.Wait()
		}
		if slow.Load() != 8 || fast.Load() != 10 || r.Failures() != 2 {
			t.Fatal("saturated hook affected another observer")
		}
		cancel()
		synctest.Wait()
		r.Publish(ctx, Message{})
		synctest.Wait()
		if r.Failures() != 10 || fast.Load() != 10 || slow.Load() != 8 {
			t.Fatal("dispatch survived cancellation")
		}
	})
}
