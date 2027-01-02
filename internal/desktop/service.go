package desktop

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/ui"
)

type service struct {
	dir      string
	session  ui.Session
	lease    sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	closeErr error
}

func serve(dir string, extensions *extension.Registry) error {
	ln, e := listen(dir)
	if e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	s := &service{dir: dir, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	s.session.Extensions = extensions
	var clients sync.WaitGroup
	slots := make(chan struct{}, 12)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				s.lease.Lock()
				s.closeErr = errors.Join(s.closeErr, s.session.Close())
				s.lease.Unlock()
				ln.Close()
				close(s.done)
				return
			case now := <-ticker.C:
				// While attached the foreground event loop owns idle expiry.
				if s.lease.TryLock() {
					if err := s.session.LockIfIdle(now); err != nil {
						s.closeErr = err
						cancel()
					}
					s.lease.Unlock()
				}
			}
		}
	}()
	for {
		c, e := ln.Accept()
		if e != nil {
			cancel()
			break
		}
		select {
		case slots <- struct{}{}:
			clients.Add(1)
			go func() {
				defer clients.Done()
				defer func() { <-slots }()
				defer c.Close()
				s.handle(c)
			}()
		default:
			c.Close()
		}
	}
	<-s.done
	clients.Wait()
	return nil
}
func (s *service) handle(c net.Conn) {
	if !authorized(c, false) {
		return
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r request
	if recv(c, &r, 512) != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	switch r.Action {
	case "start", "status":
		state := "running (private locked)"
		if s.session.Unlocked() {
			state = "running (private unlocked)"
		}
		if s.ctx.Err() != nil {
			state = "stopping"
		}
		send(c, response{Status: state})
	case "stop":
		s.cancel()
		<-s.done
		if s.closeErr != nil {
			send(c, response{Status: "History close failed. Check storage."})
			return
		}
		send(c, response{Status: "stopped"})
	case "attach":
		if !s.lease.TryLock() {
			send(c, response{Status: "Another terminal is attached."})
			return
		}
		defer s.lease.Unlock()
		if s.ctx.Err() != nil {
			return
		}
		if send(c, response{Status: "attached"}) != nil {
			return
		}
		attach(s.ctx, &s.session, c, s.dir, r)
	}
}

var errIdentity = errors.New("Cannot verify the local ChatCli process. Use the same installed executable.")
