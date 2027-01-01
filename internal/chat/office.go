package chat

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/libp2p/go-libp2p/core/crypto"
)

// Announcements travel only inside the already authenticated private stream.
// Each pair owns an independent receiving key. Never ask a relay for keys.
type announcement struct {
	Origin, Public, Accepted [32]byte
}
type consent struct {
	Origin       string
	Keys         mailbox.Keys
	First, Files int
	Ready        bool
}
type subscription struct {
	consent
	ctx    context.Context
	cancel context.CancelFunc
	status string
}
type office struct {
	ctx  context.Context
	mu   sync.Mutex
	key  crypto.PrivKey
	http *http.Client
	subs map[string]*subscription
}

func (n *Client) initOffice(key crypto.PrivKey) error {
	o := &office{ctx: n.ctx, key: key, http: mailbox.NewTransport(), subs: make(map[string]*subscription)}
	n.office = o
	for id := range n.known {
		var c consent
		if err := n.vault.View(func(t *history.Tx) error { _, e := t.Get("consent/"+id, &c); return e }); err != nil {
			return err
		}
		if c.Origin != "" {
			if !mailbox.Endpoint(c.Origin) || c.Keys.Public == [32]byte{} || c.Keys.Secret == [32]byte{} {
				return history.ErrLocked
			}
			o.replace(id, c)
		}
	}
	n.workers.Add(1)
	go n.dispatch()
	return nil
}
func (o *office) replace(id string, c consent) {
	if old := o.subs[id]; old != nil {
		old.cancel()
		delete(o.subs, id)
	}
	if c.Origin != "" {
		ctx, cancel := context.WithCancel(o.ctx)
		state := "Waiting for both devices to enable the same mailbox."
		if c.Ready {
			state = "Mailbox enabled"
		}
		o.subs[id] = &subscription{c, ctx, cancel, state}
	}
}
func (o *office) stop() {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for id := range o.subs {
		o.replace(id, consent{})
	}
	o.http.CloseIdleConnections()
}
func (n *Client) Mailbox(args []string) string {
	id := n.Focus()
	if id == "" || n.office == nil {
		return "Select a verified private contact first."
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.known[id] {
		return "Unknown device"
	}
	o := n.office
	o.mu.Lock()
	defer o.mu.Unlock()
	s := o.subs[id]
	if len(args) == 0 {
		if s == nil {
			return "Mailbox off. Both devices: /mailbox on https://host while connected."
		}
		return s.status + "  /mailbox off"
	}
	var c consent
	switch {
	case len(args) == 1 && args[0] == "off":
	case len(args) == 2 && args[0] == "on" && mailbox.Endpoint(args[1]):
		if s != nil {
			return "Already configured. Use /mailbox off before changing servers."
		}
		if conn := n.sessions[id]; conn == nil || !conn.mail {
			return "Connect directly to this device first."
		}
		keys, e := mailbox.Generate()
		if e != nil {
			return "Cannot generate mailbox keys"
		}
		c = consent{Origin: args[1], Keys: keys}
	default:
		return "Use /mailbox on https://host or /mailbox off"
	}
	if err := n.vault.Update(func(t *history.Tx) error {
		if c.Origin == "" {
			return t.Remove("consent/" + id)
		}
		return t.Put("consent/"+id, c)
	}); err != nil {
		return "Cannot save mailbox settings"
	}
	o.replace(id, c)
	if c.Origin == "" {
		n.boxes[id].ClearMailPreview()
		return "Mailbox off. Previously uploaded items expire on the server."
	}
	return "Mailbox requested. Confirm /mailbox on both devices before disconnecting."
}
func (o *office) advertise(id string) *announcement {
	o.mu.Lock()
	defer o.mu.Unlock()
	s := o.subs[id]
	if s == nil {
		return nil
	}
	return &announcement{sha256.Sum256([]byte(s.Origin)), s.Keys.Public, s.Keys.Remote}
}
func (n *Client) negotiate(id string, a *announcement) error {
	n.mu.Lock()
	files := n.boxes[id]
	n.mu.Unlock()
	o := n.office
	o.mu.Lock()
	defer o.mu.Unlock()
	s := o.subs[id]
	if s == nil {
		return nil
	}
	if a == nil || a.Origin != sha256.Sum256([]byte(s.Origin)) || a.Public == [32]byte{} || s.Keys.Remote != [32]byte{} && a.Public != s.Keys.Remote {
		if s.Keys.Remote == [32]byte{} {
			return nil
		}
		o.replace(id, consent{})
		if files != nil {
			files.ClearMailPreview()
		}
		return n.vault.Update(func(t *history.Tx) error { return t.Remove("consent/" + id) })
	}
	if a.Public == s.Keys.Remote && (s.Ready || a.Accepted != s.Keys.Public) {
		return nil
	}
	c := s.consent
	c.Keys.Remote = a.Public
	c.Ready = a.Accepted == s.Keys.Public
	if err := n.vault.Update(func(t *history.Tx) error {
		var log directLog
		if ok, e := t.Get("log/"+id, &log); !ok || e != nil || !log.Verified {
			return denied
		}
		c.First = log.Count
		files, e := t.FileCount(id)
		if e != nil {
			return e
		}
		c.Files = files
		return t.Put("consent/"+id, c)
	}); err != nil {
		return err
	}
	o.replace(id, c)
	return nil
}
func (n *Client) dispatch() {
	defer n.workers.Done()
	o := n.office
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-tick.C:
		}
		o.mu.Lock()
		jobs := make(map[string]*subscription)
		for id, s := range o.subs {
			if s.Keys.Remote != [32]byte{} {
				jobs[id] = s
			}
		}
		o.mu.Unlock()
		for id, s := range jobs {
			if s.ctx.Err() != nil {
				continue
			}
			e := n.syncMailbox(id, s)
			o.mu.Lock()
			if o.subs[id] == s {
				if s.Ready {
					s.status = "Mailbox enabled"
				} else {
					s.status = "Waiting for direct confirmation."
				}
				if e != nil && !errors.Is(e, context.Canceled) {
					s.status = "Mailbox sync failed. Check TLS, quota, connectivity and device permissions."
				}
			}
			o.mu.Unlock()
		}
	}
}

func (n *Client) MailboxHint() string {
	id := n.Focus()
	o := n.office
	if o == nil {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	s := o.subs[id]
	if s == nil {
		return ""
	}
	if !s.Ready {
		return "Mailbox waiting - /mailbox"
	}
	if s.status != "Mailbox enabled" {
		return "Mailbox error - /mailbox"
	}
	return s.status
}
