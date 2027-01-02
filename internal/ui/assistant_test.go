package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/ai"
	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/extension"
)

func TestLocalBot(t *testing.T) {
	r := new(extension.Registry)
	if RegisterBot(r) != nil || RegisterBot(r) == nil {
		t.Fatal("registration")
	}
	for _, sent := range []bool{true, false} {
		r.Publish(t.Context(), extension.Message{ID: "no identifiers", Outgoing: sent})
	}
	until := time.Now().Add(time.Second)
	for {
		got, ok, e := r.Run(t.Context(), "/bot stats")
		if e != nil || !ok || strings.Contains(got, "identifiers") || time.Now().After(until) {
			t.Fatal(got, e)
		}
		if strings.Contains(got, "1 received, 1 sent") {
			break
		}
		time.Sleep(time.Millisecond)
	}
}

type assistantHistory struct {
	conversation
	reads int
}

func (h *assistantHistory) Entries(end int) ([]chat.Entry, error) {
	h.reads++
	return []chat.Entry{{Text: "private-text"}}, nil
}

func TestAssistantConfirmation(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "compatible")
	t.Setenv("CHATCLI_AI_MODEL", "test-model")
	t.Setenv("CHATCLI_AI_BASE_URL", "https://example.org:8443/v1")
	t.Setenv("CHATCLI_AI_API_KEY", "secret")
	h := new(assistantHistory)
	for _, line := range []string{"/ai", "/ai summary", "/ai todos yes", "/ai summary confirm", "/ai summary confirm openai", "/ai summary confirm compatible", "/ai todos confirm compatible example.org", "/ai todos confirm compatible example.org:8443 extra", "/ai unknown confirm compatible example.org:8443"} {
		run, got := new(console).prepareAI(line, "chat", h)
		if run != nil || !strings.Contains(got, "/ai summary confirm compatible example.org:8443") || strings.Contains(got, "secret") || h.reads != 0 {
			t.Fatal(line, got)
		}
	}
	line := "/ai todos confirm compatible example.org:8443"
	if run, _ := new(console).prepareAI(line, "", h); run != nil || h.reads != 0 {
		t.Fatal("missing scope")
	}
	run, _ := new(console).prepareAI(line, "chat", h)
	if run == nil || h.reads != 1 {
		t.Fatal("confirmed snapshot")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !strings.Contains(run(ctx), "cancelled") || h.reads != 1 {
		t.Fatal("cancelled inference")
	}
	t.Setenv("CHATCLI_AI_PROVIDER", "off")
	if run, _ := new(console).prepareAI(line, "chat", h); run != nil || h.reads != 1 {
		t.Fatal("disabled")
	}
}

func TestAssistantBoundaries(t *testing.T) {
	for _, name := range []string{"llama", "ollama", "cli", "openai", "deepseek", "qwen"} {
		confirm, _ := aiConsent(ai.Backend{Name: name})
		if name == "llama" && confirm != "confirm" || name != "llama" && confirm != "confirm "+name {
			t.Fatal(confirm)
		}
	}
	rows := []chat.Entry{{Text: "old"}, {Text: "withdrawn", Recalled: true}}
	for range 19 {
		rows = append(rows, chat.Entry{Text: "private-text"})
	}
	p := assistantPrompt("todos", rows)
	if strings.Contains(p.Transcript, "old") || strings.Contains(p.Transcript, "withdrawn") || strings.Count(p.Transcript, "private-text") != 19 || !strings.Contains(p.Instruction, "action items") {
		t.Fatal("selection")
	}
	if assistantPrompt("summary", nil).Transcript != "" || assistantPrompt("summary", []chat.Entry{{Text: strings.Repeat("a", 8193)}}).Transcript != "" {
		t.Fatal("limits")
	}
}

func TestAssistantCancel(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "ds")
	t.Setenv("CHATCLI_AI_MODEL", "test-model")
	t.Setenv("DEEPSEEK_API_KEY", "test-secret")
	h := new(assistantHistory)
	m := &model{console: &console{}}
	if cmd := m.askAI("/ai summary confirm openai", "room", h); cmd != nil || h.reads != 0 {
		t.Fatal("wrong destination")
	}
	cmd := m.askAI("/ai summary confirm deepseek", "room", h)
	if cmd == nil || h.reads != 1 {
		t.Fatal("not started")
	}
	if m.askAI("/ai summary confirm deepseek", "room", h) != nil || h.reads != 1 {
		t.Fatal("duplicate request")
	}
	m.askAI("/ai   cancel", "room", h)
	if m.cancelAI != nil {
		t.Fatal("request still active")
	}
	status := m.overlay
	m.finishAI(cmd().(aiResult), "room")
	if m.overlay != status || m.aiJob != nil || m.cancelAI != nil {
		t.Fatal("stale result")
	}
	m.askAI("/ai cancel", "room", h)
	if m.overlay != "No AI request running." {
		t.Fatal(m.overlay)
	}
}
