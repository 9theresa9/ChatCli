package main

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"net"
	"strings"
	"testing"
	"time"
)

func testNode(t *testing.T) *node {
	t.Helper()
	b, k, e := simulationBook()
	if e != nil {
		t.Fatal(e)
	}
	transport, e := noise.New(noise.ID, k, nil)
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	n := &node{book: b, guided: true, ln: ln, secure: transport, events: make(chan event, 32), slots: make(chan struct{}, 5), done: make(chan struct{})}
	go n.accept(ln, false)
	t.Cleanup(n.stop)
	return n
}
func hint(n *node) candidate {
	return candidate{n.self.String(), n.address(), 1, time.Now().Add(beaconLife)}
}
func TestFakeDiscoveryAndExpiry(t *testing.T) {
	a, b := testNode(t), testNode(t)
	now := time.Now()
	ip, sub, _ := net.ParseCIDR("192.168.2.1/24")
	chosen := adapter{ip: ip, prefix: sub}
	data := []byte(fmt.Sprintf("ChatCli-LAN/1 %s 5022 3", b.self.String()))
	for _, source := range []string{"192.168.3.2", "8.8.8.8", "127.0.0.1", "192.168.2.1"} {
		if _, ok := parseBeacon(data, net.ParseIP(source), chosen, a.self.String(), now); ok {
			t.Fatal("outside adapter")
		}
	}
	c, ok := parseBeacon(data, net.ParseIP("192.168.2.2"), chosen, a.self.String(), now)
	if !ok || a.approved(c.id) {
		t.Fatal("hint trusted")
	}
	r := &radar{}
	r.observe(c)
	r.observe(c)
	if list, _ := r.list(now); len(list) != 1 {
		t.Fatal("duplicate")
	}
	if list, _ := r.list(now.Add(beaconLife)); len(list) != 0 {
		t.Fatal("stale")
	}
	if a.authorize(c, now.Add(beaconLife)) {
		t.Fatal("expired selection")
	}
	if len(a.snapshot().Friends) != 0 {
		t.Fatal("stored hint")
	}
}
func TestNoisePinsSelection(t *testing.T) {
	a, b, fake := testNode(t), testNode(t), testNode(t)
	if !a.authorize(hint(b), time.Now()) || !fake.authorize(hint(a), time.Now()) {
		t.Fatal("setup")
	}
	bad := strings.Replace(fake.address(), fake.self.String(), b.self.String(), 1)
	a.connect(bad)
	waitIdle(t, a)
	if a.current() != nil || len(a.snapshot().Friends) != 0 || len(fake.snapshot().Friends) != 0 {
		t.Fatal("wrong identity accepted")
	}
	a.connect(b.address())
	waitIdle(t, a)
	if a.current() != nil || len(a.snapshot().Friends) != 0 || len(b.snapshot().Friends) != 0 {
		t.Fatal("one-sided pairing")
	}
	b.authorize(hint(a), time.Now())
	a.connect(b.address())
	for _, n := range []*node{a, b} {
		select {
		case e := <-n.events:
			if !strings.HasPrefix(e.text, "Online") {
				t.Fatal(e)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no authenticated session")
		}
		if len(n.snapshot().Friends) != 1 {
			t.Fatal("not saved")
		}
	}
}
func waitIdle(t *testing.T, n *node) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for len(n.slots) > 0 {
		if time.Now().After(until) {
			t.Fatal("still active")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestRejectAndCancel(t *testing.T) {
	a, b := testNode(t), testNode(t)
	c := hint(b)
	g := &guidedUI{stage: verify, devices: []candidate{c}, selected: c, deadline: time.Now().Add(time.Minute)}
	m := &model{console: &console{node: a}, easy: g, width: 100, height: 30}
	if fingerprint(c.id) == fingerprint(a.self.String()) || len(strings.Fields(fingerprint(c.id))) != 8 {
		t.Fatal("fingerprint")
	}
	key := func(ch rune) { m.choose(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}}, time.Now()) }
	key('n')
	if a.approved(c.id) || g.stage != browse {
		t.Fatal("rejection")
	}
	g.selected = c
	g.stage = verify
	key('y')
	if !a.approved(c.id) {
		t.Fatal("approval missing")
	}
	m.choose(tea.KeyMsg{Type: tea.KeyEsc}, time.Now())
	if a.approved(c.id) || len(a.snapshot().Friends) > 0 {
		t.Fatal("cancel retained trust")
	}
}
func TestAdapterSelection(t *testing.T) {
	l := &launch{options: []adapter{{ip: net.ParseIP("192.168.1.2")}, {ip: net.ParseIP("10.0.0.1")}}}
	if l.choice != 0 {
		t.Fatal("implicit choice")
	}
	l.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	l.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !l.selected.ip.Equal(l.options[1].ip) {
		t.Fatal("wrong interface")
	}
}
