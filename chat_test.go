package main

import (
	"bytes"
	tea "github.com/charmbracelet/bubbletea"
	"net"
	"strings"
	"sync"
	"testing"
)

func TestWire(t *testing.T) {
	var buf bytes.Buffer
	msg := "1/" + strings.Repeat("x", maxText)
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
	if writeFrame(&buf, strings.Repeat("x", maxText+22)) == nil {
		t.Fatal("large frame")
	}
}
func TestTargets(t *testing.T) {
	b, _, err := openBook(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ip         string
		lan, valid bool
	}{
		{"127.0.0.1", false, true}, {"192.168.0.1", false, false}, {"192.168.0.1", true, true}, {"8.8.8.8", true, false}, {"0.0.0.0", true, false},
	} {
		_, _, err := target("/ip4/"+tc.ip+"/tcp/8888/p2p/"+b.self.String(), tc.lan)
		if (err == nil) != tc.valid {
			t.Fatal(tc.ip)
		}
	}
	if allowed(net.ParseIP("::1"), true) {
		t.Fatal("IPv6")
	}
}
func TestBookAndUI(t *testing.T) {
	dir := t.TempDir()
	b, _, err := openBook(dir)
	if err != nil {
		t.Fatal(err)
	}
	u := &console{node: &node{book: b}, plain: true}
	m := &model{console: u, width: 80, height: 24}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/color 8")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), faces[7]) || strings.Contains(m.View(), "\x1b") {
		t.Fatal("plain mode")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 1000 {
			b.snapshot()
		}
	}()
	for i := 0; i < 11; i++ {
		other, _, err := openBook(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		response := u.command("/trust " + other.self.String() + " alias")
		if i == 10 && response != "Book full" {
			t.Fatal(response)
		}
	}
	wg.Wait()
	saved, _, err := openBook(dir)
	if err != nil || saved.Color != 8 || len(saved.Friends) != 10 || saved.self != b.self {
		t.Fatal("persistence")
	}
}
