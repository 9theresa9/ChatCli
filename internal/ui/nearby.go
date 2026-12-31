package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	"strconv"
	"strings"
	"time"
)

type step int

const (
	browse step = iota
	verify
	waiting
	chatting
	ended
	remove
)

type guidedUI struct {
	stage              step
	devices            []network.Candidate
	selected           network.Candidate
	note               string
	deadline, nextDial time.Time
}
type refresh time.Time

func pulse() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(t time.Time) tea.Msg { return refresh(t) })
}

func (m *model) scan(now time.Time) {
	g := m.easy
	if g.stage == chatting || g.stage == ended {
		return
	}
	if s := m.Current(); s != nil {
		g.stage = chatting
		g.selected.ID, g.selected.Color = s.ID, s.Color
		m.blink = false

		m.input = nil
		m.add(paint(m.plain, muted, "  输入文字，回车发送"))
		return
	}
	var failed bool
	g.devices, failed = m.Nearby(now)
	if failed {
		g.note = "发现服务不可用，请检查网络，按 Esc 返回首页。"
	}
	if g.stage == browse {
		return
	}
	if !now.Before(g.deadline) {
		m.resetSelection("配对超时，请确认两台电脑可以互访，再重新选择。")
		return
	}
	if g.stage != waiting {
		return
	}
	if !now.Before(g.nextDial) {
		m.TryPair(now)
		g.nextDial = now.Add(4 * time.Second)
	}
}

func (m *model) resetSelection(note string) {
	g := m.easy
	if !m.CancelPair() {
		g.stage = ended
		return
	}
	g.stage = browse
	g.note = note
	g.selected = network.Candidate{}
	m.input = nil
}

func (m *model) choose(k tea.KeyPressMsg, now time.Time) tea.Cmd {
	g := m.easy
	if k.Code == tea.KeyEsc {
		if g.stage == browse || g.stage == ended || g.stage == chatting {
			m.back = true
			return tea.Quit
		}
		m.resetSelection("已取消")
		return nil
	}

	if g.stage == ended {
		return nil
	}
	if g.stage == browse {
		switch k.Code {
		default:
			for _, r := range k.Text {
				if r >= '0' && r <= '9' && len(m.input) < 2 {
					m.input = append(m.input, r)
				}
			}
		case tea.KeyBackspace:
			if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
			}
		case tea.KeyEnter:
			i, _ := strconv.Atoi(string(m.input))
			m.input = nil
			if i < 1 || i > len(g.devices) || !g.devices[i-1].Valid(now) {
				g.note = "请选择列表中有效的编号"
				return nil
			}
			g.selected = g.devices[i-1]
			g.stage = verify
			g.note = ""
			g.deadline = now.Add(time.Minute)
		}
		return nil
	}
	if !now.Before(g.deadline) {
		m.resetSelection("已超时，请重新选择")
		return nil
	}
	switch strings.ToLower(k.String()) {
	case "n":
		m.resetSelection("已拒绝，本次未连接")
	case "f":
		if _, ok := m.Snapshot().Friends[g.selected.ID]; ok && g.stage == verify {
			g.stage = remove
		}
	case "y":
		if m.width < 40 || m.height < 17 {
			return nil
		}
		if g.stage == remove {
			if m.Forget(g.selected.ID) == "Removed" {
				m.resetSelection("已移除好友")
			} else {
				m.resetSelection("移除失败，请检查设备目录权限")
			}
			return nil
		}

		if g.stage != verify {
			return nil
		}
		// Refresh only the exact pinned identity and endpoint, never a list index.
		for _, d := range g.devices {
			if d.ID == g.selected.ID && d.Addr == g.selected.Addr && d.Valid(now) {
				if !m.Authorize(d, now) {
					m.resetSelection("好友簿已满或设备忙，请检查好友列表")
					return nil
				}
				g.stage = waiting
				g.deadline = now.Add(time.Minute)
				g.nextDial = now
				return nil
			}
		}
		m.resetSelection("对方已离开或地址改变，请重新核对")
	}
	return nil
}

func (m *model) panel() string {
	g := m.easy
	id := m.Self()
	netLabel := "同一 Wi-Fi"
	if !m.LAN() {
		netLabel = "本机模拟 · 临时身份"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n  ChatCli    %s    我是 %s %s\n\n", netLabel, m.doll(m.Snapshot().Color), chat.Nickname(id))
	switch g.stage {
	case browse:
		b.WriteString("  选择对方的编号，按回车。双方都要选择。   Esc 返回\n\n")
		if len(g.devices) == 0 {
			if m.LAN() {
				b.WriteString("  正在寻找附近的朋友… 请对方也选择同一 Wi-Fi。\n  访客网络或无线隔离可能阻止发现。\n")
			} else {
				b.WriteString("  再打开一个窗口运行 ChatCli，也选 2 本机模拟。\n")
			}
		}
		p := m.Snapshot()
		for i, d := range g.devices {
			state := "待核对"
			if _, ok := p.Friends[d.ID]; ok {
				state = "已保存 · 待验证"
			}
			fmt.Fprintf(&b, "  %2d    %s  %s    %s\n", i+1, m.doll(d.Color), chat.Nickname(d.ID), state)
		}
		fmt.Fprintf(&b, "\n  %s\n  编号 > %s", g.note, string(m.input))
	case verify, waiting, remove:
		if m.width < 40 || m.height < 17 {
			return "请放大窗口至至少 40 列、17 行再核对指纹。Esc 返回"
		}
		fmt.Fprintf(&b, "  我的指纹    %s\n%s\n\n  对方指纹    %s\n%s\n\n", chat.Nickname(id), chat.Fingerprint(id), chat.Nickname(g.selected.ID), chat.Fingerprint(g.selected.ID))
		if g.stage == waiting {
			b.WriteString("  已确认，等待对方确认并自动连接…   N 取消\n  一分钟内未连接将自动取消。")
		} else if g.stage == remove {
			b.WriteString("  从好友簿移除这台设备？   Y 移除   N 取消")
		} else {
			b.WriteString("  请逐组比对两块屏幕，上面的指纹要和另一屏下面的完全一致。\n  名字和颜色可被冒用。两边都核对一致后各按 Y。\n\n  Y 信任并连接    N 不一致，拒绝")
			if _, ok := m.Snapshot().Friends[g.selected.ID]; ok {
				b.WriteString("    F 移除好友")
			}
		}
	case ended:
		b.WriteString("  会话已结束。按 Esc 返回首页。")
	}
	return b.String()
}
