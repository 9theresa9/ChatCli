package chat

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/libp2p/go-libp2p/core/crypto"
)

// Only a direct authenticated conversation can bind both endpoints to
// the same verified helper. The helper never supplies encryption keys.
type announcement struct {
	Route            [32]byte
	Public, Accepted [32]byte
}
type consent struct {
	Helper       string
	Second       string    `json:",omitempty"`
	Copies       []replica `json:",omitempty"`
	Keys         mailbox.Keys
	First, Files int
	Ready        bool
}
type subscription struct {
	cursor   relayCursor
	slot     uint8
	progress [2]string
	consent
	ctx    context.Context
	cancel context.CancelFunc
	status string
}
type office struct {
	ctx   context.Context
	mu    sync.Mutex
	self  string
	key   crypto.PrivKey
	subs  map[string]*subscription
	links map[string]*mailbox.Link
}

const relayKey = "relay/v1/"

func (n *Client) initOffice(key crypto.PrivKey) error {
	o := &office{ctx: n.ctx, self: n.Self(), key: key, subs: make(map[string]*subscription), links: make(map[string]*mailbox.Link)}
	n.office = o
	for id := range n.known {
		var c consent
		if err := n.vault.View(func(t *history.Tx) error { _, e := t.Get(relayKey+id, &c); return e }); err != nil {
			return err
		}
		if c.Helper != "" && n.known[c.Helper] && id != c.Helper {
			if c.Second != "" && (!n.known[c.Second] || c.Second <= c.Helper || c.Second == id) {
				return history.ErrLocked
			}
			if c.Keys.Public == [32]byte{} || c.Keys.Secret == [32]byte{} || c.Ready && c.Keys.Remote == [32]byte{} {
				return history.ErrLocked
			}
			o.replace(id, c)
		}
	}
	n.workers.Go(n.dispatch)
	return nil
}

func (o *office) replace(id string, c consent) {
	if old := o.subs[id]; old != nil {
		old.cancel()
		delete(o.subs, id)
	}
	if c.Helper != "" {
		ctx, cancel := context.WithCancel(o.ctx)
		state := "Waiting for direct confirmation."
		if c.Ready {
			state = "Relay enabled"
		}
		o.subs[id] = &subscription{ctx: ctx, cancel: cancel, consent: c, status: state}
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

// One link per authenticated device. There is no separate listener, DNS
// lookup, dial path or server process for relay traffic.
func (o *office) attach(id string) *mailbox.Link {
	o.mu.Lock()
	defer o.mu.Unlock()
	l := mailbox.NewLink(o.self, id)
	o.links[id] = l
	return l
}
func (o *office) detach(id string, l *mailbox.Link) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.links[id] == l {
		delete(o.links, id)
	}
	l.Close()
}

func (c consent) uses(id string) bool {
	return id == c.Helper || c.Second != "" && id == c.Second
}

// Pin the whole set. A peer that only understands a single helper will
// never confirm a subset of a redundant route.
func (c consent) route(self, peer string) [32]byte {
	helpers := c.Helper
	if c.Second != "" {
		helpers += "/" + c.Second
	}
	return mailbox.RouteTag(self, peer, helpers)
}

const RelayHelp = "/relay id | /relay via HELPER_ID [SECOND_ID] | /relay off | /relay allow|deny|usage ID_A ID_B"

func (n *Client) Relay(args []string) string {
	if len(args) == 1 && args[0] == "id" {
		return "Your device ID: " + n.Self()
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.office == nil {
		return "Unlock a saved private chat first."
	}
	o := n.office
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(args) == 3 && (args[0] == "allow" || args[0] == "deny" || args[0] == "usage") {
		a, b := args[1], args[2]
		if a == b || !n.known[a] || !n.known[b] {
			return "Choose two different verified contacts by full ID."
		}
		if args[0] == "usage" {
			usage, err := mailbox.Usage(n.vault, a, b)
			if err != nil {
				return "Cannot read local relay usage. Check pair permission and storage."
			}
			return fmt.Sprintf("A → B: %s · B → A: %s", usage[0], usage[1])
		}
		allow := args[0] == "allow"
		if err := n.vault.Update(func(t *history.Tx) error { return mailbox.Permit(t, a, b, allow) }); err != nil {
			return "Cannot update local relay permissions. Check storage."
		}
		if allow {
			return "This device may now carry sealed messages between these two contacts."
		}
		return "Pair disabled. Local relay copies cleared."
	}
	id := n.focus
	if id == "" || !n.known[id] {
		return "Select a verified private contact first. " + RelayHelp
	}
	s := o.subs[id]
	if len(args) == 0 {
		if s == nil {
			return "Relay off. " + RelayHelp
		}
		if s.Second != "" {
			return s.detail()
		}
		return s.status + " via " + s.Helper + "  /relay off"
	}
	var c consent
	switch {
	case len(args) == 1 && args[0] == "off":
	case (len(args) == 2 || len(args) == 3) && args[0] == "via":
		if args[1] == id || !n.known[args[1]] {
			return "Choose a different verified local helper by full ID."
		}
		if len(args) == 3 {
			if args[2] == id || args[2] == args[1] || !n.known[args[2]] {
				return "Choose two different verified local helpers by full ID."
			}
			c.Second = args[2]
		}
		if s != nil {
			return "Use /relay off before changing helpers."
		}
		if conn := n.sessions[id]; conn == nil || !conn.mail {
			return "Connect directly to this contact first."
		}
		keys, err := mailbox.Generate()
		if err != nil {
			return "Cannot generate local relay keys."
		}
		c.Helper, c.Keys = args[1], keys
		if c.Second != "" && c.Second < c.Helper {
			c.Helper, c.Second = c.Second, c.Helper
		}
	default:
		return RelayHelp
	}
	if e := n.vault.Update(func(t *history.Tx) error {
		if c.Helper == "" {
			return t.Remove(relayKey + id)
		}
		return t.Put(relayKey+id, c)
	}); e != nil {
		return "Cannot save relay preference."
	}
	o.replace(id, c)
	if c.Helper == "" {
		n.boxes[id].ClearMailPreview()
		return "Relay off. Existing copies on helpers expire within seven days."
	}
	return "Relay requested. Both contacts must select the same helper set before disconnecting."
}

func (o *office) advertise(id string) *announcement {
	o.mu.Lock()
	defer o.mu.Unlock()
	if s := o.subs[id]; s != nil {
		return &announcement{s.route(o.self, id), s.Keys.Public, s.Keys.Remote}
	}
	return nil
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
	if a == nil || a.Route != s.route(o.self, id) || a.Public == [32]byte{} || s.Keys.Remote != [32]byte{} && a.Public != s.Keys.Remote {
		if s.Keys.Remote == [32]byte{} {
			return nil
		}
		o.replace(id, consent{})
		if files != nil {
			files.ClearMailPreview()
		}
		return n.vault.Update(func(t *history.Tx) error { return t.Remove(relayKey + id) })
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
		return t.Put(relayKey+id, c)
	}); err != nil {
		return err
	}
	o.replace(id, c)
	return nil
}

func (n *Client) dispatch() {
	o := n.office
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	sweep := time.NewTicker(time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-sweep.C:
			if err := mailbox.Sweep(n.vault); err != nil {
				n.emit(Event{Kind: Notice, Text: "Relay cleanup failed. Check storage."})
			}
			continue
		case <-tick.C:
		}
		o.mu.Lock()
		jobs := maps.Clone(o.subs)
		o.mu.Unlock()
		for id, s := range jobs {
			for i, h := range [2]string{s.Helper, s.Second} {
				if h == "" || s.Keys.Remote == [32]byte{} || s.ctx.Err() != nil {
					continue
				}
				// The last direct confirmation can be lost. Poll after the
				// peer key is pinned but send new content only when Ready.
				o.mu.Lock()
				link := o.links[h]
				round := *s
				o.mu.Unlock()
				round.slot = 1 << i
				err := mailbox.ErrOffline
				if link != nil {
					err = n.syncMailbox(id, &round, link)
				}
				o.mu.Lock()
				if o.subs[id] == s {
					s.cursor, s.Copies = round.cursor, round.Copies
					s.progress[i] = relayStatus(err)
					s.status = s.summary()
				}
				o.mu.Unlock()
			}
		}
	}
}

func relayStatus(err error) string {
	switch {
	case err == nil:
		return "Relay enabled"
	case errors.Is(err, mailbox.ErrFull):
		return "Relay full. Will retry"
	case errors.Is(err, mailbox.ErrOffline):
		return "Relay enabled (helper offline)"
	case errors.Is(err, history.ErrLocked):
		return "Check local storage"
	default:
		return "Relay sync failed. Check pair permission and connection"
	}
}
func (s *subscription) summary() string {
	if !s.Ready {
		return "Waiting for direct confirmation."
	}
	if s.Second == "" {
		return s.progress[0]
	}
	active := 0
	for _, status := range s.progress {
		if status == "Relay enabled" {
			active++
		}
	}
	return fmt.Sprintf("Relay enabled (%d/2 syncing)", active)
}
func (s *subscription) detail() string {
	counts := [2]int{}
	pending, cleanup := 0, 0
	for _, r := range s.Copies {
		if r.Expiry <= time.Now().Unix() {
			continue
		}
		if r.Done {
			cleanup++
			continue
		}
		if r.Copies != bothHelpers {
			pending++
		}
		for i := range counts {
			if r.Copies&(1<<i) != 0 {
				counts[i]++
			}
		}
	}
	return fmt.Sprintf("%s · %d awaiting replication · %d awaiting cleanup\n%s: %s (%d copies)\n%s: %s (%d copies)\n/relay off", s.status, pending, cleanup, s.Helper, s.progress[0], counts[0], s.Second, s.progress[1], counts[1])
}

func (n *Client) RelayHint() string {
	id := n.Focus()
	o := n.office
	if o == nil {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if s := o.subs[id]; s != nil {
		return s.status
	}
	return ""
}
