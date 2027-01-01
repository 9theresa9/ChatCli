package network

import (
	"net"
	"sync"
)

// IsolatedLoopback gives cooperating simulations their own discovery
// endpoints. Only UDP destinations are shared, never identities or beacons.
// The zero Adapter continues to use the public simulation ports.
func IsolatedLoopback() Adapter {
	return Adapter{loopback: &loopbackPeers{addresses: make(map[*Radar]*net.UDPAddr)}}
}

type loopbackPeers struct {
	mu        sync.Mutex
	addresses map[*Radar]*net.UDPAddr
}

func (p *loopbackPeers) join(r *Radar) func() {
	p.mu.Lock()
	p.addresses[r] = r.rx.LocalAddr().(*net.UDPAddr)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.addresses, r)
		p.mu.Unlock()
	}
}

func (p *loopbackPeers) targets(r *Radar) []*net.UDPAddr {
	p.mu.Lock()
	defer p.mu.Unlock()
	var targets []*net.UDPAddr
	for peer, addr := range p.addresses {
		if peer != r && peer.group == r.group {
			targets = append(targets, addr)
		}
	}
	return targets
}
