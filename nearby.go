package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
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
	*radar
	stage              step
	devices            []candidate
	selected           candidate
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
	if s := m.current(); s != nil {
		g.stage = chatting
		g.close()
		m.input = nil
		m.add("已连接 " + nickname(s.id) + "。输入文字后按回车发送，Esc 返回首页。")
		return
	}
	var failed bool
	g.devices, failed = g.list(now)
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
	if m.self.String() < g.selected.id && !now.Before(g.nextDial) && len(m.slots) == 0 {
		m.connect(g.selected.addr)
		g.nextDial = now.Add(4 * time.Second)
	}
}
func (m *model) resetSelection(note string) {
	m.cancelPair()
	g := m.easy
	g.stage = browse
	g.note = note
	g.selected = candidate{}
	m.input = nil
}
func (m *model) choose(k tea.KeyMsg, now time.Time) tea.Cmd {
	g := m.easy
	if k.Type == tea.KeyEsc {
		if g.stage == browse || g.stage == ended || g.stage == chatting {
			m.back = true
			return tea.Quit
		}
		m.resetSelection("已取消")
		return nil
	}
	if k.Paste {
		return nil
	}
	if g.stage == ended {
		return nil
	}
	if g.stage == browse {
		switch k.Type {
		case tea.KeyRunes:
			for _, r := range k.Runes {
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
			if i < 1 || i > len(g.devices) || !g.devices[i-1].valid(now) {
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
		if _, ok := m.snapshot().Friends[g.selected.id]; ok && g.stage == verify {
			g.stage = remove
		}
	case "y":
		if g.stage == remove {
			if m.command("/forget "+g.selected.id) == "Removed" {
				m.resetSelection("已移除好友")
			} else {
				m.resetSelection("移除失败，请检查设备目录权限")
			}
			return nil
		}
		if m.width < 40 || m.height < 17 {
			return nil
		}
		if g.stage != verify {
			return nil
		}
		// Refresh only the exact pinned identity and endpoint, never a list index.
		for _, d := range g.devices {
			if d.id == g.selected.id && d.addr == g.selected.addr && d.valid(now) {
				if !m.authorize(d, now) {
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
	id := m.self.String()
	netLabel := "同一 Wi-Fi"
	if !m.lan {
		netLabel = "本机模拟 · 临时身份"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n  ChatCli    %s    我是 %s %s\n\n", netLabel, m.doll(m.snapshot().Color), nickname(id))
	switch g.stage {
	case browse:
		b.WriteString("  选择对方的编号，按回车。双方都要选择。   Esc 返回\n\n")
		if len(g.devices) == 0 {
			if m.lan {
				b.WriteString("  正在寻找附近的朋友… 请对方也选择同一 Wi-Fi。\n  访客网络或无线隔离可能阻止发现。\n")
			} else {
				b.WriteString("  再打开一个窗口运行 ChatCli，也选 2 本机模拟。\n")
			}
		}
		p := m.snapshot()
		for i, d := range g.devices {
			state := "待核对"
			if _, ok := p.Friends[d.id]; ok {
				state = "已保存 · 待验证"
			}
			fmt.Fprintf(&b, "  %2d    %s  %s    %s\n", i+1, m.doll(d.color), nickname(d.id), state)
		}
		fmt.Fprintf(&b, "\n  %s\n  编号 > %s_", g.note, string(m.input))
	case verify, waiting, remove:
		if m.width < 40 || m.height < 17 {
			return "请放大窗口至至少 40 列、17 行再核对指纹。Esc 返回"
		}
		fmt.Fprintf(&b, "  我的指纹    %s\n%s\n\n  对方指纹    %s\n%s\n\n", nickname(id), fingerprint(id), nickname(g.selected.id), fingerprint(g.selected.id))
		if g.stage == waiting {
			b.WriteString("  已确认，等待对方确认并自动连接…   N 取消\n  一分钟内未连接将自动取消。")
		} else if g.stage == remove {
			b.WriteString("  从好友簿移除这台设备？   Y 移除   N 取消")
		} else {
			b.WriteString("  当面交叉核对两屏的全部指纹。我的应等于对方屏幕的对方指纹。\n  名字和颜色可被冒用。两边都核对一致后各按 Y。\n\n  Y 信任并连接    N 不一致，拒绝")
			if _, ok := m.snapshot().Friends[g.selected.id]; ok {
				b.WriteString("    F 移除好友")
			}
		}
	case ended:
		b.WriteString("  会话已结束。按 Esc 返回首页。")
	}
	return b.String()
}
