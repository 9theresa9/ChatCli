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
