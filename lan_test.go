package main

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestPrivateChoices(t *testing.T) {
	for _, s := range []string{"10.0.0.1", "172.16.0.9", "192.168.1.2"} {
		if !private4(net.ParseIP(s)) {
			t.Fatalf("missing %s", s)
		}
	}
	for _, s := range []string{"", "0.0.0.0", "::", "127.0.0.1", "1.1.1.1", "169.254.4.9", "fd00::1", "172.32.1.1"} {
		if private4(net.ParseIP(s)) {
			t.Fatalf("unexpected %s", s)
		}
	}
}
func TestLANCommands(t *testing.T) {
	b, _, err := openBook(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &node{book: b, ln: ln, slots: make(chan struct{}, 5), done: make(chan struct{})}
	defer n.stop()
	go n.accept(ln, false)
	u := &console{node: n, plain: true}
	addr := u.command("/addr")
	if !strings.Contains(u.welcome(), "Local simulation only") || !strings.Contains(u.command("/status"), "ADDR "+addr) {
		t.Fatal("missing local mode or address")
	}
	for _, cmd := range []string{"/lan", "/lan 0.0.0.0", "/lan 8.8.8.8", "/lan ::", "/lan 127.0.0.1"} {
		u.command(cmd)
		if n.lan || n.ln != ln || u.command("/addr") != addr {
			t.Fatal("changed listener", cmd)
		}
	}
	n.slots <- struct{}{}
	if !strings.Contains(u.command("/lan 192.168.1.2"), "Busy") {
		t.Fatal("pending connection")
	}
	<-n.slots
	n.port = 65536
	if !strings.Contains(u.command("/lan 192.168.1.2"), "unchanged") || n.ln != ln {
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
	if !strings.Contains(u.command("/local"), "Local simulation only") || n.lan {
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

func TestChoiceGuidance(t *testing.T) {
	rows := []string{"  /lan 10.1.2.3  Wi-Fi", "  /lan 192.168.0.9  VPN"}
	got := formatChoices(rows, nil)
	for _, row := range rows {
		if !strings.Contains(got, row) {
			t.Fatal("missing choice")
		}
	}
	if !strings.Contains(formatChoices(nil, errors.New("blocked")), "YOUR_PRIVATE_IPV4") {
		t.Fatal("missing fallback")
	}
	if !strings.Contains(formatChoices(nil, nil), "No private IPv4") {
		t.Fatal("missing offline guidance")
	}
}
