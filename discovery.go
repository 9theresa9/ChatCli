package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/net/ipv4"
)

const (
	discoveryPort = 47936
	beaconLife    = 10 * time.Second
	maxNearby     = 10
)

type adapter struct {
	iface  net.Interface
	ip     net.IP
	prefix *net.IPNet
}

func adapters() []adapter {
	ifs, _ := net.Interfaces()
	var out []adapter
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ip, prefix, e := net.ParseCIDR(a.String())
			if e == nil && private4(ip) {
				out = append(out, adapter{i, ip.To4(), prefix})
			}
		}
	}
	return out
}
func (a adapter) accepts(ip net.IP) bool {
	if a.prefix == nil {
		return ip.Equal(net.IPv4(127, 0, 0, 1))
	}
	return private4(ip) && a.prefix.Contains(ip) && !ip.Equal(a.ip)
}

type candidate struct {
	id, addr string
	color    int
	expires  time.Time
}

func (c candidate) valid(now time.Time) bool { return now.Before(c.expires) }

// Announcements are unauthenticated hints. Only use the datagram source
// as the candidate address. Never take a hostname or display text off wire.
func parseBeacon(data []byte, src net.IP, a adapter, self string, now time.Time) (candidate, bool) {
	if len(data) > 112 || !a.accepts(src) {
		return candidate{}, false
	}
	parts := strings.Split(string(data), " ")
	if len(parts) != 4 || parts[0] != "ChatCli-LAN/1" || parts[1] == self || len(parts[1]) != 52 {
		return candidate{}, false
	}
	id, err := peer.Decode(parts[1])
	if err != nil || id.String() != parts[1] {
		return candidate{}, false
	}
	if _, err = id.ExtractPublicKey(); err != nil {
		return candidate{}, false
	}
	port, e := strconv.ParseUint(parts[2], 10, 16)
	col, err := strconv.Atoi(parts[3])
	if e != nil || port == 0 || err != nil || col < 1 || col > 10 {
		return candidate{}, false
	}
	return candidate{parts[1], fmt.Sprintf("/ip4/%s/tcp/%d/p2p/%s", src, port, id), col, now.Add(beaconLife)}, true
}

type radar struct {
	rx, tx *net.UDPConn
	dst    *net.UDPAddr
	mu     sync.Mutex
	nearby []candidate
	failed bool
}

func (r *radar) close() {
	r.rx.Close()
	if r.tx != r.rx {
		r.tx.Close()
	}
}
func (r *radar) list(now time.Time) ([]candidate, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	live := r.nearby[:0]
	for _, c := range r.nearby {
		if c.valid(now) {
			live = append(live, c)
		}
	}
	r.nearby = live
	return append([]candidate(nil), live...), r.failed
}
func (r *radar) observe(c candidate) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, v := range r.nearby {
		if v.id == c.id {
			if v.addr == c.addr {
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
func discover(n *node, a adapter) (*radar, error) {
	r := &radar{}
	if a.prefix == nil {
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
			return nil, fmt.Errorf("本机模拟只需两个窗口，请关闭多余的模拟窗口")
		}
	} else {
		r.dst = &net.UDPAddr{IP: net.IPv4(239, 255, 73, 21), Port: discoveryPort}
		var err error
		r.rx, err = net.ListenMulticastUDP("udp4", &a.iface, r.dst)
		if err != nil {
			return nil, err
		}
		r.tx, err = net.ListenUDP("udp4", &net.UDPAddr{IP: a.ip})
		if err != nil {
			r.rx.Close()
			return nil, err
		}
		p := ipv4.NewPacketConn(r.tx)
		if err = p.SetMulticastInterface(&a.iface); err == nil {
			err = p.SetMulticastTTL(1)
		}
		if err != nil {
			r.close()
			return nil, err
		}
	}
	self := n.self.String()
	data := []byte(fmt.Sprintf("ChatCli-LAN/1 %s %d %d", self, n.ln.Addr().(*net.TCPAddr).Port, n.snapshot().Color))
	go r.loop(a, self, data)
	return r, nil
}
func (r *radar) loop(a adapter, self string, data []byte) {
	var buf [113]byte
	for {
		if _, err := r.tx.WriteToUDP(data, r.dst); err != nil {
			break
		}
		until := time.Now().Add(2 * time.Second)
		r.rx.SetReadDeadline(until)
		for i := 0; i < 64; i++ {
			size, src, err := r.rx.ReadFromUDP(buf[:])
			if err != nil {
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
			if c, ok := parseBeacon(buf[:size], src.IP, a, self, time.Now()); ok {
				r.observe(c)
			}
		}
		// Bound packet processing even on a noisy network.
		if d := time.Until(until); d > 0 {
			time.Sleep(d)
		}
	}
	r.mu.Lock()
	r.failed = true
	r.mu.Unlock()
}
