package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/chat"
)

const groupHelp = "/admin MEMBER on|off · /alias MEMBER label|- · /joins\n/notice [text|off] · /pinmsg [N|off] · /all text\n/poll question | first | second · /vote N OPTION · /results N"

var groupActions = []actionItem{
	{"/admin", "MEMBER on | off · content moderation only"},
	{"/notice", "[text | off] · read or publish announcement"},
	{"/pinmsg", "[N | off] · read or pin a message"},
	{"/alias", "MEMBER label | - · local only"},
	{"/poll", "question | option | option · public votes"},
	{"/vote", "N OPTION · public vote"},
	{"/results", "N · count votes"},
	{"/all", "text · notify all members"},
	{"/joins", "Local membership history"},
}

func (u *roomUI) memberLabel(id string) string {
	name := chat.Nickname(id)
	for _, p := range u.snapshot.Members {
		if p.ID != id {
			continue
		}
		if p.Alias != "" {
			name = p.Alias + " (" + name + ")"
		}
		if p.Admin {
			name += " [admin]"
		}
		break
	}
	return name
}

func (u *roomUI) groupTools(line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) == 0 || u.room == nil {
		return "", false
	}
	arg := strings.TrimSpace(strings.TrimPrefix(line, f[0]))
	num := 0
	if len(f) > 1 {
		num, _ = strconv.Atoi(f[1])
	}
	switch f[0] {
	case "/admin", "/alias":
		if num < 1 || num > len(u.snapshot.Members) || len(f) < 3 {
			return "Choose a member from /members. " + groupHelp, true
		}
		id := u.snapshot.Members[num-1].ID
		if f[0] == "/admin" {
			if len(f) != 3 || f[2] != "on" && f[2] != "off" {
				break
			}
			return result("Content permissions updated. Only the owner manages membership.", u.room.SetAdmin(id, f[2] == "on")), true
		}
		label := strings.TrimSpace(strings.TrimPrefix(arg, f[1]))
		if label == "-" {
			label = ""
		}
		return result("Local alias updated.", u.room.SetMemberAlias(id, label)), true
	case "/notice", "/pinmsg":
		kind := "notice"
		if f[0] == "/pinmsg" {
			kind = "pin"
		}
		if len(f) == 1 {
			s, e := u.room.Board(kind)
			return result(s, e), true
		}
		if kind == "pin" && (len(f) != 2 || num <= 0 && arg != "off") {
			break
		}
		return result("Board updated.", u.room.PublishBoard(kind, arg, num)), true
	case "/all":
		if arg == "" {
			break
		}
		return result("Mention sent.", u.room.PublishBoard("all", arg, 0)), true
	case "/poll":
		return result("Poll posted. Votes are public.", u.room.Poll(arg)), true
	case "/vote":
		if len(f) != 3 || num < 1 {
			break
		}
		option, err := strconv.Atoi(f[2])
		if err != nil || option < 1 {
			break
		}
		return result("Public vote recorded.", u.room.Vote(num, option)), true
	case "/results":
		if len(f) != 2 || num < 1 {
			break
		}
		s, err := u.room.Results(num)
		return result(s, err), true
	case "/joins":
		if len(f) != 1 {
			break
		}
		lines := []string{"Local membership observations"}
		for _, event := range u.room.MembershipEvents() {
			status := "left"
			if event.Joined {
				status = "joined"
			}
			lines = append(lines, fmt.Sprintf("%s v%d · %s #%s %s", time.UnixMilli(event.At).Format("01-02 15:04"), event.Version, chat.Nickname(event.ID), suffix(event.ID), status))
		}
		return strings.Join(lines, "\n"), true
	default:
		return "", false
	}
	return groupHelp, true
}
