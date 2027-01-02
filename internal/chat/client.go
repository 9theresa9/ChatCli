package chat

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

type Config struct {
	Extensions         *extension.Registry
	Name               string
	Pass               []byte
	Color              int
	Dir, LAN           string
	Port               int
	Guided, Simulation bool
	ContactsOnly       bool
	Background         bool
	Adapter            network.Adapter
}

func Open(cfg Config) (*Client, error) {
	return openPrivateNetwork(cfg, (*Client).joinTrusted)
}

func openPrivateNetwork(cfg Config, join func(*Client, string) error) (*Client, error) {
	dir, lan, port, guided := cfg.Dir, cfg.LAN, cfg.Port, cfg.Guided
	if cfg.ContactsOnly && (lan != "" || guided || cfg.Simulation) {
		return nil, fmt.Errorf("contacts require a local private session")
	}
	ip := "127.0.0.1"
	if lan != "" {
		a := net.ParseIP(lan)
		if !network.Private4(a) {
			return nil, fmt.Errorf("use a local private IPv4 address")
		}
		ip = a.String()
		if !cfg.Adapter.IsLAN() || !cfg.Adapter.IP.Equal(a) {
			var ok bool
			cfg.Adapter, ok = localAdapter(a)
			if !ok {
				return nil, fmt.Errorf("select a local private IPv4 adapter")
			}
		}
	}
	var b *identity.Book
	var key crypto.PrivKey
	var vault *history.Store
	var err error
	if cfg.Simulation {
		b, key, err = identity.Simulation()
	} else {
		vault, b, key, err = openPrivate(dir, cfg.Pass)
	}
	if err != nil {
		return nil, err
	}
	if vault != nil {
		name, e := privateName(dir, vault)
		if e != nil {
			vault.Close()
			return nil, e
		}
		if name != "" {
			cfg.Name = name
		}
	}
	makeTransport := network.NewMailbox
	if cfg.Simulation {
		makeTransport = network.New
	}
	transport, err := makeTransport(key)
	if err != nil {
		if vault != nil {
			vault.Close()
		}
		return nil, fmt.Errorf("Noise initialization failed")
	}
	ln, err := network.Listen(ip, port)
	if err != nil {
		if vault != nil {
			vault.Close()
		}
		return nil, fmt.Errorf("cannot bind %s:%d, check local IPv4 and port", ip, port)
	}
	n := &Client{extensions: cfg.Extensions, dir: dir, name: cfg.Name, sessions: make(map[string]*session), known: make(map[string]bool), boxes: make(map[string]*transfer.Hub), dialing: make(map[string]bool), Files: transfer.New(dir), adapter: cfg.Adapter, background: cfg.Background, guided: guided || cfg.ContactsOnly, devices: b, secure: transport, ln: ln, port: port, lan: lan != "", events: make(chan Event, 32), slots: make(chan struct{}, 16)}

	if !cfg.Simulation {
		n.vault = vault
		n.Files = transfer.Archived(dir, n.vault, false)
		for id := range n.Snapshot().Friends {
			if e := n.remember(id, false); e != nil {
				n.vault.Close()
				ln.Close()
				return nil, e
			}
		}

	}
	if cfg.Color != 0 && !n.SetColor(cfg.Color) {
		ln.Close()
		if n.vault != nil {
			n.vault.Close()
		}
		return nil, fmt.Errorf("Could not save your avatar")
	}
	if guided {
		r, e := network.Discover(cfg.Adapter, b.Self.String(), ln.Addr().(*net.TCPAddr).Port, b.Snapshot().Color)
		if e != nil {
			ln.Close()
			if n.vault != nil {
				n.vault.Close()
			}
			return nil, fmt.Errorf("Discovery failed. Check your adapter and ports or use /advanced. %w", e)
		}
		n.radar = r

	}
	n.ctx, n.cancel = context.WithCancel(context.Background())
	if n.vault != nil {
		if e := n.initOffice(key); e != nil {
			n.Close()
			return nil, e
		}
	}
	if n.radar != nil && n.vault != nil {
		n.workers.Add(1)
		go n.reconnect()
	}
	if n.vault != nil {
		fail := func() { n.emit(Event{Kind: Notice, Text: "Auto-delete stopped. Check storage."}) }
		if expire(n.vault, time.Now(), n.expireRead) != nil {
			fail()
		}
		n.workers.Go(func() { sweepRead(n.ctx, n.vault, n.expireRead, fail) })
		n.planWake = make(chan struct{}, 1)
		n.workers.Go(n.runSchedule)
	}
	n.startAccept(ln, n.lan)
	if cfg.ContactsOnly {
		n.restoreNetwork(join)
	}
	return n, nil
}

type Kind uint8

const (
	Notice Kind = iota
	Connected
	Disconnected
	Message
)

type Event struct {
	Kind       Kind
	From, Text string
	Color      int
}
type session struct {
	files *transfer.Link
	mail  bool
	net.Conn
	id     string
	color  int
	sendMu sync.Mutex // serialize legacy queue admission and the matching history write
	out    chan string
}

// Discovery may still serve a snapshot while Close drains its worker.
type discovery interface {
	List(time.Time) ([]network.Candidate, bool)
	Close()
}

type privateDiscovery interface {
	discovery
	Guard(string)
	Revoke()
	Paused() bool
}

type Client struct {
	extensions       *extension.Registry
	office           *office
	name, dir, focus string
	known, dialing   map[string]bool
	sessions         map[string]*session
	boxes            map[string]*transfer.Hub
	revision         atomic.Uint64
	closeOnce        sync.Once
	closeErr         error
	background       bool
	vault            *history.Store
	workers          sync.WaitGroup
	planWake         chan struct{}
	Files            *transfer.Hub
	adapter          network.Adapter
	devices          *identity.Book
	radar            privateDiscovery
	ln               net.Listener
	port             int
	secure           *network.Transport
	lan              bool
	events           chan Event
	slots            chan struct{}
	ctx              context.Context
	cancel           context.CancelFunc
	mu               sync.Mutex
	active           *session
	focusVersion     uint64 // guarded by mu, advanced by manual dials and explicit selections
	guided           bool
	permit           network.Candidate
}

func (n *Client) current() *session { n.mu.Lock(); defer n.mu.Unlock(); return n.active }
func (n *Client) Close()            { n.closeOnce.Do(n.shutdown) }
func (n *Client) shutdown() {
	n.mu.Lock()
	n.cancel()
	n.office.stop()
	radar := n.radar
	n.radar = nil
	n.ln.Close()
	for _, s := range n.sessions {
		s.Close()
	}
	n.mu.Unlock()
	if radar != nil {
		radar.Close()
	}
	n.workers.Wait()
	if n.vault != nil {
		n.closeErr = n.vault.Close()
	}
}

// Shutdown waits for the private store and reports final close failures.
func (n *Client) Shutdown() error { n.Close(); return n.closeErr }

func (n *Client) emit(e Event) {
	// Detached sessions have no event consumer. Durable messages and receipts
	// already live in the encrypted store, so only transient notices may drop.
	if (n.guided || n.background) && n.vault != nil {
		select {
		case n.events <- e:
		default:
		}
		return
	}
	if n.guided && e.Kind == Notice {
		// Unsolicited handshake failures must not flood the menu.
		return
	}
	select {
	case n.events <- e:
	case <-n.ctx.Done():
	}
}

// Called during initialization or under mu before shutdown begins.
func (n *Client) startAccept(ln net.Listener, lan bool) {
	n.workers.Go(func() { n.accept(ln, lan) })
}

func (n *Client) accept(ln net.Listener, lan bool) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		n.mu.Lock()
		source := c.RemoteAddr().(*net.TCPAddr).IP
		if n.ctx.Err() != nil || ln != n.ln || ((lan || n.guided) && (!n.adapter.Accepts(source) || n.wifiPausedLocked())) || !network.Allowed(source, lan) || (n.active != nil && n.vault == nil) {
			n.mu.Unlock()
			c.Close()
			continue
		}
		select {
		case n.slots <- struct{}{}:
			n.workers.Go(func() { n.run(c, "", "", nil, 0) })
		default:
			c.Close()
		}
		n.mu.Unlock()
	}
}

func (n *Client) Connect(addr string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctx.Err() != nil {
		return "Client closed"
	}
	if n.guided && n.permit.Addr != addr {
		return "Unconfirmed address"
	}
	endpoint, id, err := network.Target(addr, n.lan)
	if err != nil {
		if !n.lan {
			return "Local only. For Wi-Fi use /lan first. Paste the full /ip4/... address"
		}
		return "Invalid address. Ask for a fresh /addr (private IPv4 only)"
	}
	if host, _, _ := net.SplitHostPort(endpoint); n.lan && !n.adapter.Accepts(net.ParseIP(host)) {
		return "Choose a peer on the selected Wi-Fi subnet"
	}
	if !n.approvedLocked(id.String()) {
		return "Untrusted. Verify full ID out of band before /trust"
	}
	if n.active != nil {
		return "Busy. Use /disconnect first"
	}
	select {
	case n.slots <- struct{}{}:
		var local *net.TCPAddr
		if n.lan {
			local = &net.TCPAddr{IP: n.ln.Addr().(*net.TCPAddr).IP}
		}
		var selection uint64
		if !n.guided {
			n.focusVersion++
			selection = n.focusVersion
		}
		n.workers.Go(func() { n.run(nil, endpoint, id, local, selection) })
		return "Connecting..."
	default:
		return "Busy"
	}
}

func (n *Client) run(raw net.Conn, endpoint string, want peer.ID, local *net.TCPAddr, selection uint64) {
	defer func() { <-n.slots }()

	outbound := raw == nil
	c, id, err := n.secure.Authenticate(n.ctx, raw, endpoint, want, local)
	if err != nil {
		n.emit(Event{Text: err.Error()})
		return
	}
	defer c.Close()
	if !n.approved(id) {
		n.emit(Event{Text: "Rejected untrusted peer"})
		return
	}
	color, err := network.Exchange(c, n.Snapshot().Color)
	if err != nil {
		n.emit(Event{Text: "Peer refused or incompatible. Check both /friends lists and versions"})
		return
	}
	s := &session{Conn: c, id: id, color: color, out: make(chan string, 8), mail: network.SupportsMail(c)}
	if !n.activate(s, selection) {
		return
	}
	defer func() {
		n.mu.Lock()
		if n.active == s {
			n.active = nil
		}
		delete(n.sessions, id)
		n.revision.Add(1)
		n.mu.Unlock()
		n.emit(Event{Kind: Disconnected, Text: "Disconnected " + id})
	}()
	n.emit(Event{Kind: Connected, Text: fmt.Sprintf("Online %s (color %d)", id, color)})

	files := s.files
	if files != nil {
		defer files.Close()
	}
	if s.mail {
		n.mailLoop(s, outbound, files)
		return
	}
	network.Pump(c, s.out, func(body string) {
		if n.saveDirect(id, directMessage{ID: randomID(), Text: body, Color: mailColor(color)}, false) != nil {
			c.Close()
			n.emit(Event{Text: "History write failed. Check disk space."})
			return
		}
		n.emit(Event{Kind: Message, From: id, Text: body, Color: color})
	}, files)
}

func (n *Client) Address() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	a := n.ln.Addr().(*net.TCPAddr)
	return fmt.Sprintf("/ip4/%s/tcp/%d/p2p/%s", a.IP, a.Port, n.Self())
}

// The command loop owns the listener. Workers receive immutable snapshots.
// Reserve inbound slots under the same lock as a mode change so that even
// a just-accepted connection cannot cross the transition.
func (n *Client) SwitchMode(ip string) string {
	if n.guided {
		return "Return to the menu to change networks"
	}
	lan := ip != "127.0.0.1"
	if lan && !network.Private4(net.ParseIP(ip)) {
		return "Use /lan followed by your private IPv4"
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ctx.Err() != nil {
		return "Client closed"
	}
	if len(n.slots) != 0 || n.active != nil {
		return "Busy. Disconnect or wait for pending connections first"
	}
	if n.ln.Addr().(*net.TCPAddr).IP.Equal(net.ParseIP(ip)) {
		return "Already listening on " + ip
	}
	var adapter network.Adapter
	if lan {
		var ok bool
		adapter, ok = localAdapter(net.ParseIP(ip))
		if !ok {
			return "Cannot find local adapter. Current mode unchanged"
		}
	}
	next, err := network.Listen(ip, n.port)
	if err != nil {
		return "Cannot bind. Check local adapter and port. Current mode unchanged"
	}
	old := n.ln
	n.ln, n.lan, n.adapter = next, lan, adapter
	old.Close()
	n.startAccept(next, lan)
	return ""
}

type Online struct {
	ID    string
	Color int
}

func (n *Client) Current() *Online {
	if s := n.current(); s != nil {
		return &Online{s.id, s.color}
	}
	return nil
}

func (n *Client) Self() string               { return n.devices.Self.String() }
func (n *Client) LAN() bool                  { n.mu.Lock(); defer n.mu.Unlock(); return n.lan }
func (n *Client) Snapshot() identity.Profile { return n.devices.Snapshot() }
func (n *Client) Events() <-chan Event       { return n.events }
func (n *Client) Done() <-chan struct{}      { return n.ctx.Done() }
func (n *Client) Nearby(now time.Time) ([]network.Candidate, bool) {
	n.mu.Lock()
	radar := n.radar
	n.mu.Unlock()
	if radar == nil {
		return nil, false
	}
	return radar.List(now)
}
func (n *Client) Disconnect() {
	if s := n.current(); s != nil {
		s.Close()
	}
}

func (n *Client) Send(line string) string {
	return n.SendTo(n.Focus(), line)
}

// SendTo targets one device without changing the selected conversation.
// Only verified private contacts can receive queued messages.
func (n *Client) SendTo(id, line string) string {
	if parseChange(line).kind != "" {
		return "Reserved action header. Use a message command."
	}
	return n.sendText(id, line)
}
func (n *Client) sendText(id, line string) string {
	if !textsafe.Printable(line, network.MaxText) {
		return "Invalid text"
	}
	n.mu.Lock()
	if n.ctx.Err() != nil {
		n.mu.Unlock()
		return "Client closed"
	}
	s, name, known := n.sessions[id], n.name, n.known[id]
	n.mu.Unlock()
	if id == "" || n.vault != nil && !known {
		return "Offline. Use /connect"
	}
	if known && (s == nil || s.mail) {
		_, e := n.persist(id, directMessage{ID: randomID(), Text: line, Name: name, Color: mailColor(n.Snapshot().Color), At: time.Now().UnixMilli()}, true, true)
		if e != nil {
			return "Not saved. Check private history and disk space."
		}
		return ""
	}
	if s == nil {
		return "Offline. Use /connect"
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	profile := n.Snapshot()
	if _, trusted := profile.Friends[id]; !trusted {
		return "Offline. Use /connect"
	}
	if n.vault != nil && name != "" {
		line = name + ": " + line
		if len(line) > network.MaxText {
			return "Invalid text"
		}
	}
	if len(s.out) == cap(s.out) {
		return "Queue full"
	}
	if n.saveDirect(id, directMessage{ID: randomID(), Text: line, Color: mailColor(profile.Color), At: time.Now().UnixMilli()}, true) != nil {
		return "History write failed. Check disk space."
	}
	select {
	case s.out <- line:
		return ""
	default:
		return "Queue full"
	}
}

// Resume is called by the exclusive terminal owner before exposing any data.
func (n *Client) Resume(pass []byte) bool { return n.vault != nil && n.vault.CheckPass(pass) }
func (n *Client) Guided() bool            { return n.guided }
func (n *Client) Detach() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.permit = network.Candidate{}
	for _, box := range n.boxes {
		box.CancelPreview()
	}
	if n.guided {
		n.active = nil
		n.focus = ""
	}
}

// Manual addresses must obey the same subnet boundary as discovery.
func localAdapter(ip net.IP) (network.Adapter, bool) {
	adapters, _ := network.Adapters(false) // partial enumeration is sufficient for an exact address
	for _, a := range adapters {
		if a.IP.Equal(ip) && a.IsLAN() {
			return a, true
		}
	}
	return network.Adapter{}, false
}
