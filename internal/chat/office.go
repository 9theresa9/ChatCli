package chat

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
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
	Pin          string `json:",omitempty"`
	Origin       string
	Keys         mailbox.Keys
	First, Files int
	Ready        bool
}
type subscription struct {
	// Only the serial dispatcher advances this hint, reset on consent change.
	readCursor uint64
	http       *http.Client
	consent
	ctx    context.Context
	cancel context.CancelFunc
	status string
	failed bool
}
type office struct {
	ctx   context.Context
	mu    sync.Mutex
	key   crypto.PrivKey
	roots *x509.CertPool
	subs  map[string]*subscription
}

func (n *Client) initOffice(key crypto.PrivKey, roots *x509.CertPool) error {
	o := &office{ctx: n.ctx, key: key, roots: roots, subs: make(map[string]*subscription)}
	n.office = o
	for id := range n.known {
		var c consent
		if err := n.vault.View(func(t *history.Tx) error { _, e := t.Get("consent/"+id, &c); return e }); err != nil {
			return err
		}
		if c.Origin != "" {
			if c.Keys.Public == [32]byte{} || c.Keys.Secret == [32]byte{} {
				return history.ErrLocked
			}
			// A legacy origin rejected by stricter URL checks must not
			// block access to local history or fall back to unpinned TLS.
			if !mailbox.Endpoint(c.Origin) || c.Pin != "" && !mailbox.ValidPin(c.Pin) {
				continue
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
		old.http.CloseIdleConnections()
		delete(o.subs, id)
	}
	if c.Origin != "" {
		ctx, cancel := context.WithCancel(o.ctx)
		state := "Waiting for both devices to enable the same mailbox."
		if c.Ready {
			state = "Keys confirmed. Checking mailbox."
		}
		o.subs[id] = &subscription{consent: c, ctx: ctx, cancel: cancel, status: state, http: mailbox.NewTransport(o.roots, c.Pin)}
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
}

const MailboxHelp = "/mailbox on https://host[:port] [sha256/PIN] | /mailbox id | /mailbox off"

func (n *Client) Mailbox(args []string) string {
	if len(args) == 1 && args[0] == "id" && n.office != nil {
		return "Your device ID: " + n.Self()
	}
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
			return "Mailbox off. Both devices must opt in while connected. " + MailboxHelp
		}
		trust := "system TLS"
		if s.Pin != "" {
			trust = "TLS + " + s.Pin
		}
		return s.status + "  " + s.Origin + "  " + trust + "  /mailbox off"
	}
	var c consent
	switch {
	case len(args) == 1 && args[0] == "off":
	case (len(args) == 2 || len(args) == 3) && args[0] == "on" && mailbox.Endpoint(args[1]):
		if len(args) == 3 {
			if !mailbox.ValidPin(args[2]) {
				return "Invalid SPKI pin. Use sha256/ followed by the base64 SHA-256 digest."
			}
			c.Pin = args[2]
		}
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
		c.Origin, c.Keys = args[1], keys
	default:
		return "Use " + MailboxHelp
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
			round := *s
			e := n.syncMailbox(id, &round)
			o.mu.Lock()
			if o.subs[id] == s {
				s.readCursor = round.readCursor
				if s.Ready {
					s.status = "Mailbox enabled"
				} else {
					s.status = "Waiting for direct confirmation."
				}
				s.failed = e != nil && !errors.Is(e, context.Canceled)
				if s.failed {
					s.status = "Mailbox sync failed. " + mailboxIssue(e)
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
	if s.failed {
		return "Mailbox error - /mailbox"
	}
	return s.status
}

func mailboxIssue(err error) string {
	switch {
	case errors.Is(err, mailbox.ErrPin):
		return "Server pin mismatch. Verify the key with the administrator."
	case errors.Is(err, mailbox.ErrTLS):
		return "Check the TLS certificate, hostname and device clock."
	case errors.Is(err, context.DeadlineExceeded):
		return "Request timed out. Check connectivity."
	case errors.Is(err, mailbox.HTTPError(403)):
		return "Access denied. Check the device pair and clocks."
	case errors.Is(err, mailbox.HTTPError(429)):
		return "Server busy or quota exceeded. Retrying."
	case errors.Is(err, mailbox.ErrInvalid):
		return "Invalid or unverifiable delivery."
	case errors.Is(err, history.ErrLocked):
		return "Check local history and disk space."
	default:
		return "Check the mailbox server and connectivity."
	}
}
