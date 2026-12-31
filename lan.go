package main

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// Read local interface configuration only. No broadcast, probing or discovery.
func localChoices() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var rows []string
	var partial error
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, e := iface.Addrs()
		if e != nil {
			partial = e
			continue
		}
		for _, addr := range addrs {
			ip, _, e := net.ParseCIDR(addr.String())
			if e == nil && private4(ip) {
				name := iface.Name
				if !printable(name, 80) {
					name = fmt.Sprintf("interface #%d", iface.Index)
				}
				rows = append(rows, fmt.Sprintf("  /lan %-15s  %s", ip.String(), name))
			}
		}
	}
	sort.Strings(rows)
	return rows, partial
}
func private4(ip net.IP) bool { return ip.To4() != nil && ip.IsPrivate() }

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
func (n *node) address() string {
	a := n.ln.Addr().(*net.TCPAddr)
	return fmt.Sprintf("/ip4/%s/tcp/%d/p2p/%s", a.IP, a.Port, n.self.String())
}
func (n *node) mode() string {
	if n.lan {
		return "Wi-Fi / LAN"
	}
	return "Local simulation only"
}

const pairing = "1. Both: verify full IDs face to face, then /trust OTHER_ID alias\n2. One side: /connect OTHER_ADDR   |   /addr shows your address alone"

func (u *console) welcome() string {
	hint := ""
	if !u.lan {
		hint = choices() + "\n"
	}
	if !u.plain {
		if !u.lan {
			hint = "仅本机模拟。两台电脑请各自输入 /lan 加本机 Wi-Fi 私网地址。\n" + hint
		}
		return u.command("/status") + "\n" + hint + "双方当面核对完整 ID 后各自添加信任，仅一人发起连接。\n" + pairing
	}
	return u.command("/status") + "\n" + hint + pairing
}

// The command loop owns the listener. Workers receive immutable snapshots.
// Reserve inbound slots under the same lock as a mode change so that even
// a just-accepted connection cannot cross the transition.
func (n *node) switchMode(ip string) string {
	lan := ip != "127.0.0.1"
	if lan && !private4(net.ParseIP(ip)) {
		return "Use /lan followed by your private IPv4"
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.slots) != 0 || n.active != nil {
		return "Busy. Disconnect or wait for pending connections first"
	}
	if n.ln.Addr().(*net.TCPAddr).IP.Equal(net.ParseIP(ip)) {
		return "Already listening on " + ip
	}
	next, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", ip, n.port))
	if err != nil {
		return "Cannot bind. Check local adapter and port. Current mode unchanged"
	}
	old := n.ln
	n.ln, n.lan = next, lan
	old.Close()
	go n.accept(next, lan)
	return ""
}
