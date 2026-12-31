package chat

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"net"

	"sync"
	"time"
)

type Config struct {
	Color              int
	Dir, LAN           string
	Port               int
	Guided, Simulation bool
	Adapter            network.Adapter
}

func Open(cfg Config) (*Client, error) {
	dir, lan, port, guided := cfg.Dir, cfg.LAN, cfg.Port, cfg.Guided
	ip := "127.0.0.1"
	if lan != "" {
		a := net.ParseIP(lan)
		if !network.Private4(a) {
			return nil, fmt.Errorf("use a local private IPv4 address")
		}
		ip = a.String()
	}
	load := identity.Open
	if cfg.Simulation {
		load = func(string) (*identity.Book, crypto.PrivKey, error) { return identity.Simulation() }
	}
	b, key, err := load(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot open identity or profile")
	}
	transport, err := network.New(key)
	if err != nil {
		return nil, fmt.Errorf("Noise initialization failed")
	}
	ln, err := network.Listen(ip, port)
	if err != nil {
		return nil, fmt.Errorf("cannot bind %s:%d, check local IPv4 and port", ip, port)
	}
	n := &Client{Files: transfer.New(dir), adapter: cfg.Adapter, guided: guided, devices: b, secure: transport, ln: ln, port: port, lan: lan != "", events: make(chan Event, 32), slots: make(chan struct{}, 5), done: make(chan struct{})}

	if cfg.Color != 0 && !n.SetColor(cfg.Color) {
		ln.Close()
		return nil, fmt.Errorf("Could not save your avatar")
	}
	if guided {
		r, e := network.Discover(cfg.Adapter, b.Self.String(), ln.Addr().(*net.TCPAddr).Port, b.Snapshot().Color)
		if e != nil {
			ln.Close()
			return nil, fmt.Errorf("Discovery failed. Check your adapter and ports or use /advanced. %w", e)
		}
		n.radar = r
	}
	go n.accept(ln, n.lan)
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
	net.Conn
	id    string
	color int
	out   chan string
}
type Client struct {
	Files   *transfer.Hub
	adapter network.Adapter
	devices *identity.Book
	radar   *network.Radar
	ln      net.Listener
	port    int
	secure  *network.Transport
	lan     bool
	events  chan Event
	slots   chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	active  *session
	guided  bool
	permit  network.Candidate
}

func (n *Client) current() *session { n.mu.Lock(); defer n.mu.Unlock(); return n.active }
func (n *Client) Close() {
	close(n.done)
	if n.radar != nil {
		n.radar.Close()
	}
	n.ln.Close()
	if s := n.current(); s != nil {
		s.Close()
	}
}

func (n *Client) emit(e Event) {
	if n.guided && e.Kind == Notice {
		// Unsolicited handshake failures must not flood the menu.
		return
	}
	select {
	case n.events <- e:
	case <-n.done:
	}
}

func (n *Client) accept(ln net.Listener, lan bool) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		n.mu.Lock()
		source := c.RemoteAddr().(*net.TCPAddr).IP
		if ln != n.ln || (n.guided && !n.adapter.Accepts(source)) || !network.Allowed(source, lan) || n.active != nil {
			n.mu.Unlock()
			c.Close()
			continue
		}
		select {
		case n.slots <- struct{}{}:
			go n.run(c, "", "", nil)
		default:
			c.Close()
		}
		n.mu.Unlock()
	}
}

func (n *Client) Connect(addr string) string {
	if n.guided {
		n.mu.Lock()
		pinned := n.permit.Addr == addr
		n.mu.Unlock()
		if !pinned {
			return "Unconfirmed address"
		}
	}
	endpoint, id, err := network.Target(addr, n.lan)
	if err != nil {
		if !n.lan {
			return "Local only. For Wi-Fi use /lan first. Paste the full /ip4/... address"
		}
		return "Invalid address. Ask for a fresh /addr (private IPv4 only)"
	}
	if !n.approved(id.String()) {
		return "Untrusted. Verify full ID out of band before /trust"
	}
	if n.current() != nil {
		return "Busy. Use /disconnect first"
	}
	select {
	case n.slots <- struct{}{}:
		var local *net.TCPAddr
		if n.lan {
			local = &net.TCPAddr{IP: n.ln.Addr().(*net.TCPAddr).IP}
		}
		go n.run(nil, endpoint, id, local)
		return "Connecting..."
	default:
		return "Busy"
	}
}

func (n *Client) run(raw net.Conn, endpoint string, want peer.ID, local *net.TCPAddr) {
	defer func() { <-n.slots }()

	c, id, err := n.secure.Authenticate(raw, endpoint, want, local)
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
	s := &session{c, id, color, make(chan string, 8)}
	if !n.activate(s) {
		return
	}
	defer func() {
		n.mu.Lock()
		n.active = nil
		n.mu.Unlock()
		n.emit(Event{Kind: Disconnected, Text: "Disconnected " + id})
	}()
	n.emit(Event{Kind: Connected, Text: fmt.Sprintf("Online %s (color %d)", id, color)})

	var files *transfer.Link
	if network.SupportsFiles(c) {
		files = n.Files.Attach(id)
		defer files.Close()
	}
	network.Pump(c, s.out, func(body string) { n.emit(Event{Kind: Message, From: id, Text: body, Color: color}) }, files)
}

func (n *Client) Address() string {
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
	if len(n.slots) != 0 || n.active != nil {
		return "Busy. Disconnect or wait for pending connections first"
	}
	if n.ln.Addr().(*net.TCPAddr).IP.Equal(net.ParseIP(ip)) {
		return "Already listening on " + ip
	}
	next, err := network.Listen(ip, n.port)
	if err != nil {
		return "Cannot bind. Check local adapter and port. Current mode unchanged"
	}
	old := n.ln
	n.ln, n.lan = next, lan
	old.Close()
	go n.accept(next, lan)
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

func (n *Client) Self() string                                     { return n.devices.Self.String() }
func (n *Client) LAN() bool                                        { return n.lan }
func (n *Client) Snapshot() identity.Profile                       { return n.devices.Snapshot() }
func (n *Client) Events() <-chan Event                             { return n.events }
func (n *Client) Done() <-chan struct{}                            { return n.done }
func (n *Client) Nearby(now time.Time) ([]network.Candidate, bool) { return n.radar.List(now) }
func (n *Client) Disconnect() {
	if s := n.current(); s != nil {
		s.Close()
	}
}

func (n *Client) Send(line string) string {
	if !textsafe.Printable(line, network.MaxText) {
		return "Invalid text"
	}
	s := n.current()
	if s == nil {
		return "Offline. Use /connect"
	}
	select {
	case s.out <- line:
		return ""
	default:
		return "Queue full"
	}
}
