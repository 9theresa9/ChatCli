package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/ai"
	"github.com/9theresa9/ChatCli/internal/chat"
)

type previewHistory struct {
	conversation
	rows  []chat.Entry
	reads int
}

func (h *previewHistory) Entries(end int) ([]chat.Entry, error) {
	h.reads++
	if end <= 0 || end > len(h.rows) {
		end = len(h.rows)
	}
	return h.rows[:end], nil
}
func (h *previewHistory) UnreadEntries(scope string, end int) ([]chat.Entry, error) {
	h.reads++
	return h.rows[1:2], nil
}

func TestAssistantScopeAndRedaction(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "ollama")
	t.Setenv("CHATCLI_AI_MODEL", "local")
	h := &previewHistory{rows: []chat.Entry{{Number: 1, Text: "excluded"}, {Number: 2, Text: "visible user@example.org"}, {Number: 3, Text: "recalled", Recalled: true}}}
	u := new(console)
	for _, task := range []string{"preview summary #2-3", "preview todos #2", "unread", "ask last:2 why?", "reply #2", "polish #2", "translate #2 中文", "explain #2", "review #2", "meeting last:2", "find #2 where?"} {
		run, status := u.prepareAI("/ai "+task, "peer", h)
		if run != nil || !strings.Contains(status, "visible [redacted]") || strings.Contains(status, "excluded") || strings.Contains(status, "recalled") {
			t.Fatal(task, status)
		}
	}
	reads := h.reads
	for _, cmd := range []string{"ask none email x@example.org", "polish email x@example.org"} {
		run, status := u.prepareAI("/ai "+cmd, "peer", h)
		if run != nil || h.reads != reads || !strings.Contains(status, "[redacted]") {
			t.Fatal(status)
		}
	}
	if _, ok := parseAIRequest([]string{"polish", "last:1", "other text"}); ok {
		t.Fatal("ambiguous polish request")
	}
	for _, cmd := range []string{"ask", "translate #2", "review #0", "meeting last:21", "find #2-1 x", "unread bad", "preview review #1-21", "test", "test confirm openai"} {
		if run, _ := u.prepareAI("/ai "+cmd, "peer", h); run != nil || h.reads != reads {
			t.Fatal(cmd)
		}
	}
	if run, _ := u.prepareAI("/ai test confirm ollama", "peer", h); run == nil || h.reads != reads {
		t.Fatal("probe read history")
	}
}

func TestAssistantBoundPreview(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "ollama")
	t.Setenv("CHATCLI_AI_MODEL", "local")
	h := &previewHistory{rows: []chat.Entry{{Number: 1, Text: strings.Repeat("测试 ", 180)}}}
	u := new(console)
	preview := func() {
		t.Helper()
		run, s := u.prepareAI("/ai review", "peer", h)
		if run != nil || !strings.Contains(s, "/ai confirm ollama") {
			t.Fatal(s)
		}
	}
	const confirm = "/ai confirm ollama"
	preview()
	if run, s := u.prepareAI("/ai page 2", "peer", h); run != nil || !strings.Contains(s, "preview 2/") {
		t.Fatal(s)
	}
	if run, _ := u.prepareAI(confirm, "different", h); run != nil {
		t.Fatal("scope")
	}
	preview()
	t.Setenv("CHATCLI_AI_MODEL", "other")
	if run, _ := u.prepareAI(confirm, "peer", h); run != nil {
		t.Fatal("destination")
	}
	preview()
	u.pendingAI.until = time.Now().Add(-time.Second)
	if run, _ := u.prepareAI(confirm, "peer", h); run != nil {
		t.Fatal("expired")
	}
	preview()
	h.rows[0].Text = "edited"
	if run, _ := u.prepareAI(confirm, "peer", h); run != nil {
		t.Fatal("changed body")
	}
	preview()
	h.rows = append(h.rows, chat.Entry{Number: 2, Text: "later"})
	if run, _ := u.prepareAI(confirm, "peer", h); run == nil {
		t.Fatal("preview not anchored")
	}
	if run, _ := u.prepareAI(confirm, "peer", h); run != nil {
		t.Fatal("replay")
	}
	preview()
	m := &model{console: u}
	m.askAI("/ai cancel", "peer", h)
	if u.pendingAI != nil {
		t.Fatal("cancel")
	}
}

func TestAssistantEncryptedPreferences(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "")
	t.Setenv("CHATCLI_GGUF", "")
	dir := t.TempDir()
	pass := []byte("secret passphrase")
	r, err := chat.OpenRoom(dir, pass, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	const model = "local-private-model"
	if s := configureAI(r, []string{"use", "ollama", model}); !strings.Contains(s, "updated") {
		t.Fatal(s)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "room.db"))
	if err != nil || bytes.Contains(raw, []byte(model)) {
		t.Fatal("plaintext settings")
	}
	r, err = chat.OpenRoom(dir, pass, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if cfg, err := r.AssistantConfig(nil); err != nil || cfg.Provider != "ollama" || cfg.Model != model {
		t.Fatal(cfg, err)
	}
	if s := configureAI(r, []string{"use", "openai", "sk-private"}); strings.Contains(s, "sk-private") {
		t.Fatal("echoed key")
	}
	configureAI(r, []string{"reset"})
	if cfg, err := r.AssistantConfig(nil); err != nil || cfg != (ai.Config{}) {
		t.Fatal(cfg, err)
	}
}
