package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/9theresa9/ChatCli/internal/chat"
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
