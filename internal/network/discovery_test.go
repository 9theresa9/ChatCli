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
	r.observe(c)
	r.observe(c)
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
