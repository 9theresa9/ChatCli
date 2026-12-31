package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/libp2p/go-libp2p/core/peer"
)

var faces = []string{"[o^o]", "{v.v}", "<u_u>", "(=w=)", "[+.+]", "{*o*}", "<^v^>", "(o_O)", "[x-x]", "{~w~}"}
var inks = []int{81, 210, 120, 221, 177, 215, 45, 207, 150, 111}

type console struct {
	*node
	plain, blink bool
}

func (u *console) doll(i int) string {
	face := faces[i-1]
	if u.blink {
		face = face[:1] + "-.-" + face[4:]
	}
	if u.plain {
		return face
	}
	return fmt.Sprintf("\033[38;5;%dm%s\033[0m", inks[i-1], face)
}
func (u *console) format(e event) string {
	if e.from == "" {
		return e.text
	}
	p := u.snapshot()
	f, ok := p.Friends[e.from]
	if !ok {
		return ""
	}
	if f.Color != e.color {
		f.Color = e.color
		p.Friends[e.from] = f
		u.save(p)
	}
	return u.doll(e.color) + " " + f.Alias + " #" + suffix(e.from) + " > " + e.text
}
func suffix(id string) string { return id[len(id)-8:] }

const help = "/status  /friends  /color 1..10  /disconnect  /exit\n/trust ID alias  /forget ID  /connect /ip4/.../tcp/.../p2p/ID"

func (u *console) command(line string) string {
	args := strings.Fields(line)
	if len(args) == 0 {
		return ""
	}
	if !printable(line, maxText) {
		return "Invalid text (1..4096 UTF-8 bytes, printable only)"
	}
	p := u.snapshot()
	s := u.current()
	switch args[0] {
	case "/status":
		addr := u.ln.Addr().String()
		host, port, _ := strings.Cut(addr, ":")
		status := "offline"
		if s != nil {
			status = "online " + s.id
		}
		return fmt.Sprintf("ID %s\nADDR /ip4/%s/tcp/%s/p2p/%s\n%s me %d | %s", u.self.String(), host, port, u.self.String(), u.doll(p.Color), p.Color, status)
	case "/color":
		if len(args) != 2 {
			var choices []string
			for i := 1; i <= 10; i++ {
				choices = append(choices, fmt.Sprintf("%d%s", i, u.doll(i)))
			}
			return strings.Join(choices, " ")
		}
		i, err := strconv.Atoi(args[1])
		if err != nil || i < 1 || i > 10 {
			return "Choose 1..10"
		}
		p.Color = i
		if !u.save(p) {
			return "Save failed"
		}
		return u.doll(i) + " Saved. Reconnect to share new color"
	case "/friends":
		var rows []string
		for k, f := range p.Friends {
			state := "-"
			if s != nil && s.id == k {
				state = "+"
				f.Color = s.color
			}
			rows = append(rows, state+" "+u.doll(f.Color)+" "+f.Alias+" "+k)
		}
		sort.Strings(rows)
		return fmt.Sprintf("Friends %d/10 (+ connected)\n%s", len(rows), strings.Join(rows, "\n"))
	case "/trust":
		if len(args) != 3 || !printable(args[2], 24) {
			return "Verify full ID independently, then /trust ID alias (max 24 bytes)"
		}
		id, err := peer.Decode(args[1])
		if err != nil || id == u.self || id.String() != args[1] {
			return "Invalid peer ID"
		}
		k := id.String()
		old, exists := p.Friends[k]
		if !exists {
			if len(p.Friends) >= 10 {
				return "Book full"
			}
			old.Color = len(p.Friends) + 1
		}
		old.Alias = args[2]
		p.Friends[k] = old
		if !u.save(p) {
			return "Save failed"
		}
		return "Trusted " + k
	case "/forget":
		if len(args) != 2 {
			return help
		}
		delete(p.Friends, args[1])
		if !u.save(p) {
			return "Save failed"
		}
		if now := u.current(); now != nil && now.id == args[1] {
			now.Close()
		}
		return "Removed"
	case "/connect":
		if len(args) != 2 {
			return help
		}
		return u.connect(args[1])
	case "/disconnect":
		if s != nil {
			s.Close()
		}
		return "Offline"
	}
	if strings.HasPrefix(args[0], "/") {
		return help
	}
	if s == nil {
		return "Offline. Use /connect"
	}
	select {
	case s.out <- line:
		return u.doll(p.Color) + " me (queued) > " + line
	default:
		return "Queue full"
	}
}
