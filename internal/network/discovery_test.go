package network

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/identity"
	"net"
	"testing"
	"time"
)

func TestFakeDiscoveryAndExpiry(t *testing.T) {
	a, _, _ := identity.Simulation()
	b, _, _ := identity.Simulation()
	now := time.Now()
	ip, sub, _ := net.ParseCIDR("192.168.2.1/24")
	chosen := Adapter{IP: ip, prefix: sub}
	data := []byte(fmt.Sprintf("ChatCli-LAN/1 %s 5022 3", b.Self.String()))
	for _, source := range []string{"192.168.3.2", "8.8.8.8", "127.0.0.1", "192.168.2.1"} {
		if _, ok := parseBeacon(data, net.ParseIP(source), chosen, a.Self.String(), now); ok {
			t.Fatal("outside adapter")
		}
	}
	c, ok := parseBeacon(data, net.ParseIP("192.168.2.2"), chosen, a.Self.String(), now)
	if !ok {
		t.Fatal("valid hint was rejected")
	}
	r := &Radar{}
	r.observe(c, now)
	r.observe(c, now)
	if list, _ := r.List(now); len(list) != 1 {
		t.Fatal("duplicate")
	}
	if list, _ := r.List(now.Add(beaconLife)); len(list) != 0 {
		t.Fatal("stale")
	}
}

func TestRadarCloseInterruptsLoop(t *testing.T) {
	other, _, err := identity.Simulation()
	if err != nil {
		t.Fatal(err)
	}
	beacon := []byte(fmt.Sprintf("ChatCli-LAN/1 %s 5022 3", other.Self.String()))
	// The final packet is the only valid beacon. Once observed, the
	// loop is either reading again or waiting after its 64-packet limit.
	for _, count := range []int{1, 64} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			// Queue the complete batch before starting the reader.
			if err := c.SetReadBuffer(128 << 10); err != nil {
				c.Close()
				t.Fatal(err)
			}
			r := &Radar{rx: c, tx: c, dst: c.LocalAddr().(*net.UDPAddr), done: make(chan struct{})}
			defer r.Close()
			for i := 1; i < count; i++ {
				if _, err := c.WriteToUDP([]byte("?"), r.dst); err != nil {
					t.Fatal(err)
				}
			}
			exited := make(chan struct{})
			go func() {
				defer close(exited)
				r.loop(Adapter{}, "self", beacon)
			}()
			deadline := time.Now().Add(time.Second)
			for {
				if list, _ := r.List(time.Now()); len(list) == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("missing loopback beacon")
				}
				time.Sleep(time.Millisecond)
			}
			r.Close()
			select {
			case <-exited:
				if _, failed := r.List(time.Now()); failed {
					t.Fatal("normal shutdown reported as failure")
				}
			case <-time.After(time.Second):
				t.Fatal("discovery did not stop promptly")
			}
		})
	}
}

func TestDiscoveryPortChangeKeepsSourcePinned(t *testing.T) {
	other, _, err := identity.Simulation()
	if err != nil {
		t.Fatal(err)
	}
	ip, subnet, _ := net.ParseCIDR("192.168.1.1/24")
	a := Adapter{IP: ip, prefix: subnet}
	r := &Radar{}
	now := time.Now()
	observe := func(source string, port int) Candidate {
		t.Helper()
		data := []byte(fmt.Sprintf("ChatCli-LAN/1 %s %d 2", other.Self.String(), port))
		c, ok := parseBeacon(data, net.ParseIP(source), a, "self", now)
		if !ok {
			t.Fatal("bad beacon")
		}
		r.observe(c, now)
		return c
	}
	first := observe("192.168.1.2", 5000)
	pinned, _ := r.List(now)
	now = now.Add(time.Second)
	next := observe("192.168.1.2", 5001)
	now = now.Add(time.Second)
	observe("192.168.1.3", 5002)
	if live, _ := r.List(now); len(live) != 1 || live[0] != next || pinned[0] != first {
		t.Fatal("port not refreshed, selection changed, or source replaced")
	}
	now = next.Expires
	moved := observe("192.168.1.3", 5002)
	if live, _ := r.List(now); len(live) != 1 || live[0] != moved {
		t.Fatal("expired address blocked rediscovery")
	}
}

func TestIsolatedDiscoveryTargets(t *testing.T) {
	a, b := IsolatedLoopback(), IsolatedLoopback()
	open := func(adapter Adapter, group bool) *Radar {
		t.Helper()
		r, err := discover(adapter, "fixture", 1234, 1, group, "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(r.Close)
		return r
	}
	first, second := open(a, false), open(a, false)
	room, other := open(a, true), open(b, false)
	for _, r := range []*Radar{second, room, other} {
		if r.rx.LocalAddr().String() == first.rx.LocalAddr().String() {
			t.Fatal("shared UDP endpoint")
		}
	}
	if targets := a.loopback.targets(first); len(targets) != 1 || targets[0].String() != second.rx.LocalAddr().String() {
		t.Fatal("unexpected discovery targets")
	}
	second.Close()
	if targets := a.loopback.targets(first); len(targets) != 0 {
		t.Fatal("stale endpoint or crossed discovery groups")
	}
}

func TestRevokedRadarIgnoresInFlightBeacon(t *testing.T) {
	r, err := Discover(IsolatedLoopback(), "self", 1234, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	now := time.Now()
	c := Candidate{ID: "peer", Expires: now.Add(beaconLife)}
	r.Guard("trusted")
	r.observe(c, now)
	r.Revoke()
	// A datagram parsed before revocation may still be waiting on r.mu.
	r.observe(c, now)
	if list, failed := r.List(now); !failed || len(list) != 0 || !r.Paused() {
		t.Fatal("revoked discovery published a candidate")
	}
}
