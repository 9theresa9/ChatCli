package chat

import (
	"context"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"net"
	"strings"
	"testing"
	"time"
)

func testNode(t *testing.T) *Client {
	t.Helper()
	b, k, e := identity.Simulation()
	if e != nil {
		t.Fatal(e)
	}
	transport, e := network.New(k)
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	n := &Client{Files: transfer.New(t.TempDir()), devices: b, guided: true, ln: ln, secure: transport, events: make(chan Event, 32), slots: make(chan struct{}, 5)}
	n.ctx, n.cancel = context.WithCancel(context.Background())
	n.startAccept(ln, false)
	t.Cleanup(n.Close)
	return n
}

func hint(n *Client) network.Candidate {
	return network.Candidate{ID: n.Self(), Addr: n.Address(), Color: 1, Expires: time.Now().Add(10 * time.Second)}
}

func TestNoisePinsSelection(t *testing.T) {
	a, b, fake := testNode(t), testNode(t), testNode(t)
	if !a.Authorize(hint(b), time.Now()) || !fake.Authorize(hint(a), time.Now()) {
		t.Fatal("setup")
	}
	bad := strings.Replace(fake.Address(), fake.Self(), b.Self(), 1)
	spoof := hint(b)
	spoof.Addr = bad
	if !a.Authorize(spoof, time.Now()) || a.Connect(bad) != "Connecting..." {
		t.Fatal("spoof setup")
	}
	waitIdle(t, a)
	if a.current() != nil || len(a.Snapshot().Friends) != 0 || len(fake.Snapshot().Friends) != 0 {
		t.Fatal("wrong identity accepted")
	}
	a.Authorize(hint(b), time.Now())
	a.Connect(b.Address())
	waitIdle(t, a)
	if a.current() != nil || len(a.Snapshot().Friends) != 0 || len(b.Snapshot().Friends) != 0 {
		t.Fatal("one-sided pairing")
	}
	b.Authorize(hint(a), time.Now())
	a.Connect(b.Address())
	for _, n := range []*Client{a, b} {
		select {
		case e := <-n.events:
			if !strings.HasPrefix(e.Text, "Online") {
				t.Fatal(e)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no authenticated session")
		}
		if len(n.Snapshot().Friends) != 1 {
			t.Fatal("not saved")
		}
	}
}

func waitIdle(t *testing.T, n *Client) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for len(n.slots) > 0 {
		if time.Now().After(until) {
			t.Fatal("still active")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCancelAndExpiry(t *testing.T) {
	a, b := testNode(t), testNode(t)
	c := hint(b)
	if a.Authorize(c, c.Expires) {
		t.Fatal("expired")
	}
	if !a.Authorize(c, time.Now()) || !a.approved(c.ID) {
		t.Fatal("missing confirmation")
	}
	a.CancelPair()
	if a.approved(c.ID) || len(a.Snapshot().Friends) > 0 {
		t.Fatal("cancel persisted")
	}
	if !a.Authorize(c, time.Now()) || a.Forget(c.ID) != "Removed" || a.approved(c.ID) {
		t.Fatal("revocation")
	}
}

func TestSwitchMode(t *testing.T) {
	n, err := Open(Config{Simulation: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	ln := n.ln
	n.slots <- struct{}{}
	if !strings.Contains(n.SwitchMode("192.168.1.2"), "Busy") {
		t.Fatal("pending connection")
	}
	<-n.slots
	n.port = 65536
	if !strings.Contains(n.SwitchMode("192.168.1.2"), "unchanged") || n.ln != ln {
		t.Fatal("bind failure")
	}
	// Exercise the live handover with a second loopback listener only.
	n.port = 0
	n.mu.Lock()
	other, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		n.mu.Unlock()
		t.Fatal(err)
	}
	n.ln = &alternateListener{other}
	n.lan = true
	n.mu.Unlock()
	ln.Close()
	if n.SwitchMode("127.0.0.1") != "" || n.lan {
		t.Fatal("switch back")
	}
	other.(*net.TCPListener).SetDeadline(time.Now().Add(time.Second))
	if _, err := other.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatal("old listener still open")
	}
}

type alternateListener struct{ net.Listener }

func (l *alternateListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("192.168.1.10"), Port: l.Listener.Addr().(*net.TCPAddr).Port}
}

func TestNearbyWithoutDiscovery(t *testing.T) {
	n := testNode(t)
	if list, failed := n.Nearby(time.Now()); list != nil || failed {
		t.Fatalf("inactive discovery returned %v, failed=%v", list, failed)
	}
}

func TestShutdownDrainsHandshakes(t *testing.T) {
	for _, phase := range []string{"noise", "hello", "outbound"} {
		t.Run(phase, func(t *testing.T) {
			n, peer := testNode(t), testNode(t)
			if !n.Authorize(hint(peer), time.Now()) {
				t.Fatal("authorize")
			}
			switch phase {
			case "noise":
				c, err := net.Dial("tcp4", n.ln.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				eventuallyRoom(t, func() bool { return len(n.slots) == 1 })
			case "hello":
				c, _, err := peer.secure.Authenticate(t.Context(), nil, n.ln.Addr().String(), n.devices.Self, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				c.SetReadDeadline(time.Now().Add(3 * time.Second))
				if _, err := c.Read(make([]byte, 64)); err != nil {
					t.Fatal(err)
				}
			case "outbound":
				// Wait for the first Noise bytes so Close cannot win before Dial.
				ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				target := hint(peer)
				target.Addr = fmt.Sprintf("/ip4/127.0.0.1/tcp/%d/p2p/%s", ln.Addr().(*net.TCPAddr).Port, target.ID)
				if !n.Authorize(target, time.Now()) || n.Connect(target.Addr) != "Connecting..." {
					t.Fatal("outbound dial failed")
				}
				deadline := time.Now().Add(3 * time.Second)
				ln.SetDeadline(deadline)
				c, err := ln.Accept()
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				c.SetReadDeadline(deadline)
				if _, err := c.Read(make([]byte, 1)); err != nil {
					t.Fatal(err)
				}
			}
			finished := make(chan struct{})
			go func() { n.Close(); close(finished) }()
			select {
			case <-finished:
			case <-time.After(2 * time.Second):
				t.Fatal("shutdown blocked on unresponsive peer")
			}
			if len(n.slots) != 0 || n.Current() != nil || n.Connect(n.Address()) != "Client closed" {
				t.Fatal("client accepted work after shutdown or leaked a slot")
			}
		})
	}
}

func TestNetworkSnapshotsDuringSwitch(t *testing.T) {
	n, err := Open(Config{Simulation: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	ready := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for first := true; ; first = false {
			n.Address()
			n.LAN()
			n.Nearby(time.Now())
			n.Connect("invalid")
			if first {
				close(ready)
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	<-ready
	n.mu.Lock()
	n.ln = &alternateListener{n.ln}
	n.lan = true
	n.mu.Unlock()
	result := n.SwitchMode("127.0.0.1")
	close(stop)
	<-done
	if result != "" || n.LAN() {
		t.Fatal("listener handover", result)
	}
	n.Close()
	if n.SwitchMode("127.0.0.1") != "Client closed" {
		t.Fatal("allowed mode switch after close")
	}
}

type testDiscovery struct {
	paused bool
	close  func()
}

func (d *testDiscovery) List(time.Time) ([]network.Candidate, bool) {
	return []network.Candidate{{ID: "candidate"}}, d.paused
}
func (d *testDiscovery) Guard(string) { d.paused = false }
func (d *testDiscovery) Revoke()      { d.paused = true }
func (d *testDiscovery) Paused() bool { return d.paused }
func (d *testDiscovery) Close()       { d.close() }

func TestDiscoveryDetachedBeforeClose(t *testing.T) {
	n := testNode(t)
	closed := false
	n.radar = &testDiscovery{close: func() {
		closed = true
		if !n.mu.TryLock() {
			t.Error("client lock held during discovery close")
			return
		}
		defer n.mu.Unlock()
		if n.radar != nil {
			t.Error("client discovery still attached")
		}
	}}
	if list, failed := n.Nearby(time.Now()); failed || len(list) != 1 || list[0].ID != "candidate" {
		t.Fatal("discovery snapshot")
	}
	n.radar.Revoke()
	if !n.WiFiPaused() {
		t.Fatal("missing network pause")
	}
	n.Close()
	if !closed || n.WiFiPaused() {
		t.Fatal("client discovery still active")
	}

	r, err := OpenRoom(t.TempDir(), []byte("test password"), true, 0)
	checkRoom(t, err)
	closed = false
	r.radar = &testDiscovery{close: func() {
		closed = true
		if !r.mu.TryLock() {
			t.Error("room lock held during discovery close")
			return
		}
		defer r.mu.Unlock()
		if r.radar != nil {
			t.Error("room discovery still attached")
		}
	}}
	checkRoom(t, r.Close())
	if !closed {
		t.Fatal("room discovery still active")
	}
}
