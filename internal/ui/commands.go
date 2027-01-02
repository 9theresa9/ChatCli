package ui

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/extension"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

type console struct {
	manage      messageManager
	nextSearch  *chat.Search
	pendingCode *codeDraft
	pendingAI   *assistantDraft
	idle        *idleLock
	alerts      *alerts
	extensions  *extension.Registry
	hosted      bool
	dir         string
	list        []chat.Conversation
	*chat.Client
	plain, blink bool
	name         string
}

func (u *console) doll(i int) string {
	face := faces[i-1]
	if u.blink {
		face = face[:1] + "-.-" + face[4:]
	}
	if u.plain {
		return face
	}
	return paint(false, inks[i-1], face)
}

func (u *console) format(e chat.Event) string {
	if e.From == "" {
		return e.Text
	}
	alias, ok := u.Sender(e.From, e.Color)
	if !ok {
		return ""
	}
	return u.doll(e.Color) + " " + alias + " #" + suffix(e.From) + " > " + e.Text
}

func suffix(id string) string { return id[len(id)-8:] }

const help = "/lan [private IPv4]  /local  /addr  /status  /friends  /color 1..10  /disconnect  /exit\n/trust ID alias  /forget ID  /connect /ip4/.../tcp/.../p2p/ID\n/history [N]   " + replyHelp + "\n" + searchHelp + "\n" + notifyHelp + "\n" + chat.RelayHelp + "\n" + privateHelp

func (u *console) custom(line string) (string, bool) {
	if u == nil {
		return "", false
	}
	if result, ok := u.idle.command(line); ok {
		return result, true
	}
	if result, ok := u.alerts.command(line); ok {
		return result, true
	}
	text, handled, err := u.extensions.Run(context.Background(), strings.TrimSpace(line))
	if err == context.DeadlineExceeded {
		return "Command timed out.", true
	}
	if err != nil {
		return "Command failed.", true
	}
	return text, handled
}

func (u *console) command(line string) string {
	args := strings.Fields(line)
	if len(args) == 0 {
		return ""
	}
	if !textsafe.Printable(line, network.MaxText) {
		return "Invalid text (1..4096 UTF-8 bytes, printable only)"
	}
	switch args[0] {
	case "/connect", "/disconnect", "/forget", "/chat", "/chats", "/contacts", "/lock", "/home", "/exit":
		u.pendingAI = nil
	}
	if result, ok := u.custom(line); ok {
		return result
	}
	if args[0] == "/reply" {
		text, err := u.reply(line)
		if err != nil {
			return err.Error()
		}
		return "me (saved) > " + text
	}
	if v, ok := u.privateCommand(line); ok {
		return v
	}
	if u.Persistent() && u.Focus() != "" {
		m := model{console: u}
		if cmd, ok := m.fileCommand(u.Transfers(), strings.TrimSpace(line)); ok {
			if cmd != nil {
				cmd()
			}
			if m.pathMode {
				return commandHelp["/send"]
			}
			return m.overlay + " " + u.Transfers().Status()
		}
	}
	p := u.Snapshot()
	s := u.Current()
	switch args[0] {
	case "/addr":
		return u.Address()
	case "/lan", "/local":
		ip := "127.0.0.1"
		if args[0] == "/lan" {
			if len(args) != 2 {
				return choices()
			}
			if !network.Private4(net.ParseIP(args[1])) {
				return "Choose a private IPv4 from /lan"
			}
			ip = args[1]
		}
		if result := u.SwitchMode(ip); result != "" {
			return result
		}
		return u.welcome()
	case "/status":
		status := "offline"
		if s != nil {
			status = "online " + s.ID
		}
		return fmt.Sprintf("ID %s\nADDR %s\n%s me %d | %s | %s", u.Self(), u.Address(), u.doll(p.Color), p.Color, status, u.mode())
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
		if u.dir != "" {
			a := loadLook(u.dir)
			a.Color = i
			if storeLook(u.dir, a) != nil {
				return "Save failed"
			}
		}
		if !u.SetColor(i) {
			return "Save failed"
		}
		return u.doll(i) + " Saved. New messages use this color."
	case "/friends":
		var rows []string
		for k, f := range p.Friends {
			state := "-"
			if s != nil && s.ID == k {
				state = "+"
				f.Color = s.Color
			}
			rows = append(rows, state+" "+u.doll(f.Color)+" "+f.Alias+" "+k)
		}
		sort.Strings(rows)
		return fmt.Sprintf("Friends %d/10 (+ connected)\n%s", len(rows), strings.Join(rows, "\n"))
	case "/trust":
		if len(args) != 3 || !textsafe.Printable(args[2], 24) {
			return "Verify full ID independently, then /trust ID alias (max 24 bytes)"
		}
		return u.Trust(args[1], args[2])
	case "/forget":
		if len(args) != 2 {
			return help
		}
		return u.Forget(args[1])
	case "/connect":
		if len(args) != 2 {
			return help
		}
		return u.Connect(args[1])
	case "/disconnect":
		u.Disconnect()
		return "Offline"
	}
	if strings.HasPrefix(args[0], "//") {
		line = unescape(line)
	} else if strings.HasPrefix(args[0], "/") {
		return help
	}
	if !u.Persistent() {
		line = named(u.name, line)
	}
	if err := u.Send(line); err != "" {
		return err
	}
	return u.doll(p.Color) + " me (saved) > " + line
}

func localChoices() ([]string, error) {
	items, err := network.Adapters(false)
	var rows []string
	for _, item := range items {
		name := item.Interface.Name
		if !textsafe.Printable(name, 80) {
			name = fmt.Sprintf("interface #%d", item.Interface.Index)
		}
		rows = append(rows, fmt.Sprintf("  /lan %-15s  %s", item.IP.String(), name))
	}
	sort.Strings(rows)
	return rows, err
}

func choices() string {
	return formatChoices(localChoices())
}

func formatChoices(rows []string, err error) string {
	if len(rows) == 0 && err != nil {
		return "Same Wi-Fi: adapter list unavailable. Check Wi-Fi settings, then /lan YOUR_PRIVATE_IPV4."
	}
	if err != nil {
		rows = append(rows, "Interface list incomplete. Check Wi-Fi settings for your private IPv4.")
	}
	if len(rows) == 0 {
		return "No private IPv4 found. Join Wi-Fi and retry /lan."
	}
	return "Same Wi-Fi: type /lan and the IPv4 of your Wi-Fi adapter. Check VPNs.\n" + strings.Join(rows, "\n")
}

func (n *console) mode() string {
	if n.LAN() {
		return "Wi-Fi / LAN"
	}
	return "Local simulation only"
}

const pairing = "1. Both: verify full IDs face to face, then /trust OTHER_ID alias\n2. One side: /connect OTHER_ADDR   |   /addr shows your address alone"

func (u *console) welcome() string {
	hint := ""
	if !u.LAN() {
		hint = choices() + "\n"
	}
	return u.command("/status") + "\n" + hint + pairing
}
