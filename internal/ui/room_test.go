package ui

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/network"
	"net"
	"strings"
	"testing"
)

func TestRoomPrompt(t *testing.T) {
	u := &roomUI{fresh: true, editor: model{console: &console{plain: true}, width: 80, height: 24}}
	u.Update(tea.PasteMsg{Content: "只用于测试的口令"})
	v := u.View()
	if strings.Contains(v.Content, "测试") || !strings.Contains(v.Content, "********") {
		t.Fatal("mask")
	}
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	u.Update(tea.PasteMsg{Content: "两次不同的测试口令"})
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if u.page != unlock || u.room != nil || len(u.editor.input) != 0 || len(u.confirmation) != 0 {
		t.Fatal("confirmation")
	}
}
func TestHistoryLongPost(t *testing.T) {
	u := &roomUI{page: talking, editor: model{console: &console{plain: true}, width: 46, height: 12}}
	u.snapshot.Self = "test-device"
	u.snapshot.Total = 1
	u.snapshot.Posts = []chat.Post{{Author: "test-device", Text: "开头" + strings.Repeat("汉字", 240) + "结尾", Color: 1}}
	if !strings.Contains(u.View().Content, "结尾") {
		t.Fatal("bottom")
	}
	for i := 0; i < 20; i++ {
		u.scroll(true)
	}
	if !strings.Contains(u.View().Content, "开头") {
		t.Fatal("top")
	}
}

func TestRoomAdapterWarning(t *testing.T) {
	u := &roomUI{editor: model{console: &console{plain: true}, width: 90, height: 24}}
	err := errors.New("enumeration failed")
	u.showAdapters([]network.Adapter{{IP: net.IPv4(192, 168, 1, 2)}}, err)
	view := u.View().Content
	if u.page != adapter || !strings.Contains(view, "192.168.1.2") || !strings.Contains(view, "could not be listed") {
		t.Fatal(view)
	}
	u.showAdapters(nil, err)
	if view = u.View().Content; !strings.Contains(view, "could not be listed") || strings.Contains(view, "No adapters found") {
		t.Fatal(view)
	}
	u.showAdapters(nil, nil)
	if view = u.View().Content; !strings.Contains(view, "No adapters found") || u.note != "" {
		t.Fatal(view)
	}
}

func TestSwitchRoomLocksPreviousSlot(t *testing.T) {
	a := &launcher{launch: &launch{dir: t.TempDir(), width: 90, height: 24, plain: true}}
	defer a.closeRoom()
	line := func(s string) {
		a.Update(tea.PasteMsg{Content: s})
		a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	line("/room 2")
	line("sample password")
	line("sample password")
	if a.child == nil || a.child.page != action {
		t.Fatal("new slot was not set up")
	}
	u := a.child
	r := u.room
	if r.Create("demo") != nil || r.Send("private context") != nil {
		t.Fatal("room setup")
	}
	u.page = talking
	u.refresh()
	line("/rooms")
	if !strings.Contains(a.View().Content, "[2]") {
		t.Fatal("missing slot")
	}
	line("/room ../1")
	if a.child != u || r.Count() != 1 {
		t.Fatal("invalid command changed room")
	}
	line("/room 1")
	if a.child == u || a.child.slot != 1 || !a.child.fresh || r.Send("late") == nil || u.room != nil || u.snapshot.Name != "" {
		t.Fatal("previous slot still open")
	}
	a.Update(roomTick{u})
	if strings.Contains(a.View().Content, "private context") {
		t.Fatal("stale view")
	}
	a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	line("/room 2")
	line("sample password")
	if a.child.page != restore || a.child.snapshot.Total != 1 {
		t.Fatal("reopen failed")
	}
	a.child.page = talking
	line("/leave")
	if a.child != nil {
		t.Fatal("room still attached")
	}
}

func TestRoomEditorWipesDeletedInput(t *testing.T) {
	for _, closing := range []bool{false, true} {
		buf := []rune("passphrase")
		u := &roomUI{}
		u.editor.input = buf[:2]
		if closing {
			if err := u.close(); err != nil {
				t.Fatal(err)
			}
		} else {
			u.reset()
		}
		for _, r := range buf {
			if r != 0 {
				t.Fatal("deleted input retained")
			}
		}
	}
}

func TestDefaultRoomIsSlotOne(t *testing.T) {
	u := &roomUI{page: talking}
	u.Update(tea.PasteMsg{Content: "/room 1"})
	u.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if u.switchTo != 0 || u.note != "Already in this room." {
		t.Fatal("reopened default room")
	}
}
