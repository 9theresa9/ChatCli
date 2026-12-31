package ui

import (
	"errors"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	tea "github.com/charmbracelet/bubbletea"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBookAndUI(t *testing.T) {
	dir := t.TempDir()
	n, err := chat.Open(chat.Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	u := &console{Client: n, plain: true}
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
			n.Snapshot()
		}
	}()
	for i := 0; i < 11; i++ {
		other, _, err := identity.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		response := u.command("/trust " + other.Self.String() + " alias")
		if i == 10 && response != "Book full" {
			t.Fatal(response)
		}
	}
	wg.Wait()
	saved, _, err := identity.Open(dir)
	if err != nil || saved.Snapshot().Color != 8 || len(saved.Snapshot().Friends) != 10 || saved.Self.String() != n.Self() {
		t.Fatal("persistence")
	}
}

func TestLANCommands(t *testing.T) {
	n, err := chat.Open(chat.Config{Simulation: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	u := &console{Client: n, plain: true}
	addr := u.command("/addr")
	if !strings.Contains(u.welcome(), "Local simulation only") || !strings.Contains(u.command("/status"), "ADDR "+addr) {
		t.Fatal("missing local mode or address")
	}
	for _, cmd := range []string{"/lan", "/lan 0.0.0.0", "/lan 8.8.8.8", "/lan ::", "/lan 127.0.0.1"} {
		u.command(cmd)
		if n.LAN() || u.command("/addr") != addr {
			t.Fatal("changed listener", cmd)
		}
	}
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

func TestRejectAndCancel(t *testing.T) {
	a, err := chat.Open(chat.Config{Simulation: true, Guided: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, _, _ := identity.Simulation()
	c := network.Candidate{ID: b.Self.String(), Expires: time.Now().Add(time.Minute)}
	g := &guidedUI{stage: verify, devices: []network.Candidate{c}, selected: c, deadline: time.Now().Add(time.Minute)}
	m := &model{console: &console{Client: a}, easy: g, width: 100, height: 30}
	if chat.Fingerprint(c.ID) == chat.Fingerprint(a.Self()) || len(strings.Fields(chat.Fingerprint(c.ID))) != 8 {
		t.Fatal("chat.Fingerprint")
	}
	key := func(ch rune) { m.choose(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}}, time.Now()) }
	key('n')
	if g.stage != browse {
		t.Fatal("rejection")
	}
	g.selected = c
	g.stage = verify
	key('y')
	if g.stage != waiting {
		t.Fatal("approval missing")
	}
	m.choose(tea.KeyMsg{Type: tea.KeyEsc}, time.Now())
	if g.stage != browse || len(a.Snapshot().Friends) > 0 {
		t.Fatal("cancel retained trust")
	}
}

func TestAdapterSelection(t *testing.T) {
	l := &launch{options: []network.Adapter{{IP: net.ParseIP("192.168.1.2")}, {IP: net.ParseIP("10.0.0.1")}}}
	if l.choice != 0 {
		t.Fatal("implicit choice")
	}
	l.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	l.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !l.selected.IP.Equal(l.options[1].IP) {
		t.Fatal("wrong interface")
	}
}
