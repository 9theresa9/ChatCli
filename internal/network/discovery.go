package network

import (
	"errors"
	"fmt"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/net/ipv4"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	discoveryPort = 47936
	beaconLife    = 10 * time.Second
	maxNearby     = 10
)

type Adapter struct {
	Interface net.Interface
	IP        net.IP
	prefix    *net.IPNet
	loopback  *loopbackPeers
}

func Adapters(multicast bool) ([]Adapter, error) {
	ifs, partial := net.Interfaces()
	var out []Adapter
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || (multicast && i.Flags&net.FlagMulticast == 0) {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			partial = err
			continue
		}
		for _, a := range addrs {
			ip, prefix, e := net.ParseCIDR(a.String())
			if e == nil && Private4(ip) {
				out = append(out, Adapter{Interface: i, IP: ip.To4(), prefix: prefix})
			}
		}
	}
	return out, partial
}

// IsLAN distinguishes an enumerated LAN adapter from loopback test discovery.
func (a Adapter) IsLAN() bool {
	return a.Interface.Index > 0 && Private4(a.IP) && a.prefix != nil && a.prefix.Contains(a.IP)
}

func (a Adapter) Accepts(ip net.IP) bool {
	if a.prefix == nil {
		return ip.Equal(net.IPv4(127, 0, 0, 1))
	}
	return Private4(ip) && a.prefix.Contains(ip) && !ip.Equal(a.IP)
}

type Candidate struct {
	ID, Addr string
	Color    int
	Expires  time.Time
}

func (c Candidate) Valid(now time.Time) bool { return now.Before(c.Expires) }

// Announcements are unauthenticated hints. Only use the datagram source
// as the Candidate address. Never take a hostname or display text off wire.
func parseBeacon(data []byte, src net.IP, a Adapter, self string, now time.Time) (Candidate, bool) {
	if len(data) > 112 || !a.Accepts(src) {
		return Candidate{}, false
	}
	parts := strings.Split(string(data), " ")
	if len(parts) != 4 || parts[0] != "ChatCli-LAN/1" || parts[1] == self || len(parts[1]) != 52 {
		return Candidate{}, false
	}
	id, err := peer.Decode(parts[1])
	if err != nil || id.String() != parts[1] {
		return Candidate{}, false
	}
	if _, err = id.ExtractPublicKey(); err != nil {
		return Candidate{}, false
	}
	port, e := strconv.ParseUint(parts[2], 10, 16)
	col, err := strconv.Atoi(parts[3])
	if e != nil || port == 0 || err != nil || col < 1 || col > 10 {
		return Candidate{}, false
	}
	return Candidate{parts[1], fmt.Sprintf("/ip4/%s/tcp/%d/p2p/%s", src, port, id), col, now.Add(beaconLife)}, true
}

type Radar struct {
	trusted string
	once    sync.Once
	worker  sync.WaitGroup
	done    chan struct{}
	rx, tx  *net.UDPConn
	dst     *net.UDPAddr
	group   bool
	mu      sync.Mutex
	nearby  []Candidate
	failed  bool
}

func (r *Radar) Close() {
	r.stop()
	r.worker.Wait()
}

func (r *Radar) stop() {
	r.once.Do(func() {
		close(r.done)
		r.rx.Close()
		if r.tx != r.rx {
			r.tx.Close()
		}
	})
}

func (r *Radar) List(now time.Time) ([]Candidate, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	live := r.nearby[:0]
	for _, c := range r.nearby {
		if c.Valid(now) {
			live = append(live, c)
		}
	}
	r.nearby = live
	return append([]Candidate(nil), live...), r.failed
}

func (r *Radar) observe(c Candidate, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failed {
		return
	}
	for i, v := range r.nearby {
		if v.ID == c.ID {
			// parseBeacon constructs the host from the datagram source. A
			// restart may change its TCP port, never a pinned selection.
			host, _, _ := strings.Cut(v.Addr, "/tcp/")
			source, _, _ := strings.Cut(c.Addr, "/tcp/")
			if host == source || !v.Valid(now) {
				r.nearby[i] = c
			}
			return
		}
	}
	if len(r.nearby) < maxNearby {
		r.nearby = append(r.nearby, c)
	}
}

// Simulation uses exactly two loopback UDP ports. LAN uses one multicast
// membership and a separate sender pinned to the selected source IP.
func Discover(a Adapter, self string, port, color int) (*Radar, error) {
	return discover(a, self, port, color, false, "")
}
func DiscoverRoom(a Adapter, self string, port, color int) (*Radar, error) {
	return discover(a, self, port, color, true, "")
}

const roomPort = 47940

func discover(a Adapter, self string, port, color int, group bool, trusted string) (*Radar, error) {
	r := &Radar{group: group, trusted: trusted, done: make(chan struct{})}
	if a.loopback != nil {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return nil, err
		}
		r.rx, r.tx = c, c
	} else if group && a.prefix == nil {
		for i := 0; i < 10; i++ {
			c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: roomPort + i})
			if e == nil {
				r.rx = c
				r.tx = c
				break
			}
		}
		if r.rx == nil {
			return nil, fmt.Errorf("No local room ports available")
		}
	} else if a.prefix == nil {
		for i := 0; i < 2; i++ {
			ip := net.IPv4(127, 0, 0, 1)
			c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: discoveryPort + 1 + i})
			if e == nil {
				r.rx = c
				r.tx = c
				r.dst = &net.UDPAddr{IP: ip, Port: discoveryPort + 2 - i}
				break
			}
		}
		if r.rx == nil {
			return nil, fmt.Errorf("Local chat needs two windows. Close any extra sessions.")
		}
	} else {
		r.dst = &net.UDPAddr{IP: net.IPv4(239, 255, 73, 21), Port: discoveryPort}
		if group {
			r.dst.Port = roomPort + 10
		}
		var err error
		r.rx, err = net.ListenMulticastUDP("udp4", &a.Interface, r.dst)
		if err != nil {
			return nil, err
		}
		r.tx, err = net.ListenUDP("udp4", &net.UDPAddr{IP: a.IP})
		if err != nil {
			r.rx.Close()
			return nil, err
		}
		p := ipv4.NewPacketConn(r.tx)
		if err = p.SetMulticastInterface(&a.Interface); err == nil {
			err = p.SetMulticastTTL(1)
		}
		if err != nil {
			r.Close()
			return nil, err
		}
	}

	data := []byte(fmt.Sprintf("ChatCli-LAN/1 %s %d %d", self, port, color))
	if a.loopback != nil {
		leave := a.loopback.join(r)
		r.worker.Go(func() {
			defer leave()
			r.loop(a, self, data)
		})
	} else {
		r.worker.Go(func() { r.loop(a, self, data) })
	}
	return r, nil
}

func (r *Radar) loop(a Adapter, self string, data []byte) {
	var buf [113]byte
	for {
		select {
		case <-r.done:
			return
		default:
		}
		if !r.permitted(a) {
			return
		}
		if a.loopback != nil {
			for _, addr := range a.loopback.targets(r) {
				if _, err := r.tx.WriteToUDP(data, addr); err != nil {
					return
				}
			}
		} else if r.group && a.prefix == nil {
			for i := 0; i < 10; i++ {
				if _, e := r.tx.WriteToUDP(data, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: roomPort + i}); e != nil {
					return
				}
			}
		} else if _, err := r.tx.WriteToUDP(data, r.dst); err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			break
		}
		until := time.Now().Add(2 * time.Second)
		r.rx.SetReadDeadline(until)
		for i := 0; i < 64; i++ {
			size, src, err := r.rx.ReadFromUDP(buf[:])
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				if e, ok := err.(net.Error); ok && e.Timeout() {
					break
				}
				if a.prefix == nil {
					break
				}
				r.mu.Lock()
				r.failed = true
				r.mu.Unlock()
				return
			}
			now := time.Now()
			if c, ok := parseBeacon(buf[:size], src.IP, a, self, now); ok {
				r.observe(c, now)
			}
		}
		// Bound packet processing even on a noisy network.
		if d := time.Until(until); d > 0 {
			select {
			case <-r.done:
				return
			case <-time.After(d):
			}
		}
	}
	r.mu.Lock()
	r.failed = true
	r.mu.Unlock()
}

func Private4(ip net.IP) bool { return ip.To4() != nil && ip.IsPrivate() }

func DiscoverTrusted(a Adapter, self string, port, color int, id string) (*Radar, error) {
	if !a.stillTrusted(id) {
		return nil, fmt.Errorf("trusted network unavailable")
	}
	return discover(a, self, port, color, false, id)
}
