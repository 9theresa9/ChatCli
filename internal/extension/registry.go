// Package extension supports trusted, compiled-in commands and text message
// observers. Handlers receive values only, never chat or storage handles.
package extension

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/9theresa9/ChatCli/internal/textsafe"
)

type Command struct {
	Name, Usage string
	Run         func(context.Context, []string) (string, error)
}

// Message describes local acceptance, including queued sends. ID is the
// verified peer ID for private chats or the signed group ID for rooms.
type Message struct {
	Muted    bool
	ID       string
	Room     bool
	Outgoing bool
	At       time.Time
}

type Hook func(context.Context, Message) error

type observer struct {
	hook  Hook
	slots chan struct{}
}

type Registry struct {
	mu       sync.RWMutex
	commands map[string]Command
	busy     map[string]bool
	hooks    []observer
	failures atomic.Uint64
}

var commandName = regexp.MustCompile(`^/[a-z][a-z0-9_-]{0,31}$`)

// Include aliases and commands unavailable on the current screen.
var reserved = strings.Fields("/accept /addr /advanced /avatar /cancel /chat /chats /color /confirm /connect /contacts /decline /disconnect /earlier /exit /export /files /forget /friends /help /history /home /invite /lan /latest /leave /local /lock /relay /members /edit /recall /delete /deletefile /star /unstar /stars /thread /react /mention /pin /mute /readers /unread /burn /device /mirror /timeline /diag /paste /queue /autolock /code /codeconfirm /codecancel /codefile /copy /ai /background /name /notify /quit /read /remember /reply /room /rooms /search /send /status /settings /inbox /drafts /lang /tail /trust /view /wifi /clear /schedule /remind /forward /select /jump /lastread /admin /alias /joins /pinmsg /notice /poll /vote /results /all /filelimit /folder /fileexpiry /bundle /comment /codeview /snippets")

func Reserved(name string) bool { return slices.Contains(reserved, name) }

func (r *Registry) Register(c Command) error {
	if !commandName.MatchString(c.Name) || c.Run == nil || !textsafe.Printable(c.Usage, 100) {
		return errors.New("invalid command")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.commands[c.Name]; ok || Reserved(c.Name) {
		return errors.New("reserved or duplicate command")
	}
	if r.commands == nil {
		r.commands = make(map[string]Command)
		r.busy = make(map[string]bool)
	}
	r.commands[c.Name] = c
	return nil
}

func (r *Registry) Commands() []Command {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	list := make([]Command, 0, len(r.commands))
	for _, c := range r.commands {
		list = append(list, c)
	}
	r.mu.RUnlock()
	slices.SortFunc(list, func(a, b Command) int { return strings.Compare(a.Name, b.Name) })
	return list
}

const timeout = 2 * time.Second

// Run bounds the caller's wait even if a command ignores cancellation.
// Its slot stays occupied until it actually exits.
func (r *Registry) Run(ctx context.Context, line string) (string, bool, error) {
	if r == nil || !strings.HasPrefix(line, "/") {
		return "", false, nil
	}
	args := strings.Fields(line)
	r.mu.Lock()
	c, ok := r.commands[args[0]]
	if !ok {
		r.mu.Unlock()
		return "", false, nil
	}
	if err := ctx.Err(); err != nil {
		r.mu.Unlock()
		return "", true, err
	}
	if r.busy[c.Name] {
		r.mu.Unlock()
		return "", true, errors.New("command busy")
	}
	r.busy[c.Name] = true
	r.mu.Unlock()
	out, err := invoke(ctx, func(ctx context.Context) (string, error) {
		defer func() {
			r.mu.Lock()
			delete(r.busy, c.Name)
			r.mu.Unlock()
		}()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return c.Run(ctx, args[1:])
	})
	if err == nil && out != "" && !textsafe.Printable(out, 4096) {
		return "", true, errors.New("invalid command output")
	}
	return out, true, err
}

func (r *Registry) OnMessage(h Hook) error {
	if h == nil {
		return errors.New("nil message hook")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hooks = append(r.hooks, observer{h, make(chan struct{}, 8)})
	return nil
}

// Publish never waits for handlers. Hooks must tolerate concurrent calls.
// A saturated observer drops events without affecting any other observer.
func (r *Registry) Publish(ctx context.Context, m Message) {
	if r == nil || ctx.Err() != nil {
		return
	}
	r.mu.RLock()
	hooks := slices.Clone(r.hooks)
	r.mu.RUnlock()
	for _, h := range hooks {
		select {
		case h.slots <- struct{}{}:
			go func() {
				_, err := invoke(ctx, func(ctx context.Context) (string, error) {
					defer func() { <-h.slots }()
					if err := ctx.Err(); err != nil {
						return "", err
					}
					return "", h.hook(ctx, m)
				})
				if err != nil {
					r.failures.Add(1)
				}
			}()
		default:
			r.failures.Add(1)
		}
	}
}

// Failures counts dropped or failed hook calls without logging plugin data.
func (r *Registry) Failures() uint64 { return r.failures.Load() }

func invoke(parent context.Context, run func(context.Context) (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var v result
		defer func() {
			if recover() != nil {
				v = result{err: errors.New("extension panicked")}
			}
			done <- v
		}()
		v.text, v.err = run(ctx)
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case v := <-done:
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return v.text, v.err
	}
}
