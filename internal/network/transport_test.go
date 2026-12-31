package network

import (
	"bytes"
	"github.com/9theresa9/ChatCli/internal/identity"
	"net"
	"strings"
	"testing"
)

func TestWire(t *testing.T) {
	var buf bytes.Buffer
	msg := "1/" + strings.Repeat("x", MaxText)
	if err := writeFrame(&buf, msg); err != nil {
		t.Fatal(err)
	}
	got, err := readFrame(&buf)
	if err != nil || got != msg {
		t.Fatal("round trip")
	}
	if _, ok := decodeMessage(got, 1); !ok {
		t.Fatal("boundary")
	}
	for _, bad := range []string{got + "x", "1/", "2/msg", "1/\x1b[2J", "1/\n", "1/\xff", "1/\u202e"} {
		if _, ok := decodeMessage(bad, 1); ok {
			t.Fatal("accepted malformed input")
		}
	}
	if _, ok := decodeMessage(got, 2); ok {
		t.Fatal("repeated sequence")
	}
	for _, raw := range []string{"", "\x00", "\x00\x00", "\xff\xff", "\x00\x02x"} {
		if _, err := readFrame(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted invalid frame")
		}
	}
	if writeFrame(&buf, strings.Repeat("x", MaxText+22)) == nil {
		t.Fatal("large frame")
	}
}

func TestTargets(t *testing.T) {
	b, _, err := identity.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ip         string
		lan, valid bool
	}{
		{"127.0.0.1", false, true}, {"192.168.0.1", false, false}, {"192.168.0.1", true, true}, {"8.8.8.8", true, false}, {"0.0.0.0", true, false},
	} {
		_, _, err := Target("/ip4/"+tc.ip+"/tcp/8888/p2p/"+b.Self.String(), tc.lan)
		if (err == nil) != tc.valid {
			t.Fatal(tc.ip)
		}
	}
	if Allowed(net.ParseIP("::1"), true) {
		t.Fatal("IPv6")
	}
}

func TestPrivateChoices(t *testing.T) {
	for _, s := range []string{"10.0.0.1", "172.16.0.9", "192.168.1.2"} {
		if !Private4(net.ParseIP(s)) {
			t.Fatalf("missing %s", s)
		}
	}
	for _, s := range []string{"", "0.0.0.0", "::", "127.0.0.1", "1.1.1.1", "169.254.4.9", "fd00::1", "172.32.1.1"} {
		if Private4(net.ParseIP(s)) {
			t.Fatalf("unexpected %s", s)
		}
	}
}
