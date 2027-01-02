package ui

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/9theresa9/ChatCli/internal/ai"
	"github.com/9theresa9/ChatCli/internal/extension"
)

// RegisterBot installs a session-only example extension. Metadata hooks are
// best effort and these counters are independent of stored history.
func RegisterBot(r *extension.Registry) error {
	if r == nil {
		return errors.New("missing command registry")
	}
	var received, sent atomic.Uint64
	const help = "/bot stats | /bot help"
	err := r.Register(extension.Command{
		Name: "/bot", Usage: help,
		Run: func(_ context.Context, args []string) (string, error) {
			if len(args) == 1 && args[0] == "stats" {
				return fmt.Sprintf("Session events: %d received, %d sent.", received.Load(), sent.Load()), nil
			}
			return help, nil
		},
	})
	if err != nil {
		return err
	}
	return r.OnMessage(func(_ context.Context, m extension.Message) error {
		if m.Outgoing {
			sent.Add(1)
		} else {
			received.Add(1)
		}
		return nil
	})
}

// A draft retains a redacted question and a fingerprint, never the conversation
// or provider. Each preview page and confirmation rechecks the same snapshot.
type assistantDraft struct {
	scope                string
	request              aiRequest
	destination, content [32]byte
	until                time.Time
}

const aiHelp = "/ai preview TASK [last:N | #N | #N-M] [text]\nsummary · todos · unread · meeting · reply · explain · review\nask QUESTION · find QUESTION · polish [draft] · translate LANGUAGE\n/ai config · /ai test · /ai cancel"

const configHelp = "/ai config use PROVIDER [MODEL] · /ai config off · /ai config reset\nopenai · deepseek · qwen · compatible · ollama · cli · llama\nKeys and custom URLs only via startup environment. Never type secrets."

type assistantVault interface {
	AssistantConfig(*ai.Config) (ai.Config, error)
}

func configureAI(c conversation, args []string) string {
	vault, ok := c.(assistantVault)
	if !ok {
		return "Open an unlocked conversation first."
	}
	var cfg ai.Config
	if len(args) == 0 {
		saved, err := vault.AssistantConfig(nil)
		if err != nil {
			return "Cannot read encrypted AI settings."
		}
		source := "startup environment"
		if saved.Provider != "" {
			source = "encrypted local settings"
		}
		status := "AI configuration from " + source + ". "
		if b, err := saved.Resolve(); err == nil {
			status += b.Name + " " + b.Target + " " + b.Model
		} else {
			status += err.Error()
		}
		return status + "\n" + configHelp
	}
	switch {
	case len(args) == 1 && args[0] == "off":
		cfg.Provider = "off"
	case len(args) == 1 && args[0] == "reset":
	case (len(args) == 2 || len(args) == 3) && args[0] == "use":
		cfg.Provider = args[1]
		if len(args) == 3 {
			cfg.Model = args[2]
		}
		if _, err := cfg.Resolve(); err != nil {
			return err.Error() + "\n" + configHelp
		}
	default:
		return configHelp
	}
	if _, err := vault.AssistantConfig(&cfg); err != nil {
		return "Cannot save encrypted AI settings."
	}
	return "Local AI settings updated. Use /ai to check the destination."
}

// Only the offline GGUF runner accepts an unqualified confirmation.
func aiConsent(b ai.Backend) (string, string) {
	confirm, warning := "confirm "+b.Name, "External plaintext. Charges may apply."
	switch b.Name {
	case "llama":
		confirm, warning = "confirm", "Offline local model."
	case "compatible":
		confirm += " " + b.Target
	case "cli", "ollama":
		warning = "Local program receives plaintext and may send it online."
	}
	return confirm, fmt.Sprintf("AI %s %s %s\n%s", b.Name, b.Target, b.Model, warning)
}

func (u *console) prepareAI(line, scope string, c conversation) (func(context.Context) string, string) {
	fields := strings.Fields(line)
	draft := u.pendingAI
	u.pendingAI = nil
	if len(fields) < 1 || fields[0] != "/ai" {
		return nil, aiHelp
	}
	if len(fields) > 1 {
		switch fields[1] {
		case "cancel":
			return nil, "AI preview discarded."
		case "config":
			return nil, configureAI(c, fields[2:])
		}
	}
	var cfg ai.Config
	if vault, ok := c.(assistantVault); ok {
		var err error
		cfg, err = vault.AssistantConfig(nil)
		if err != nil {
			return nil, "Cannot read encrypted AI settings."
		}
	}
	b, err := cfg.Resolve()
	if err != nil {
		return nil, err.Error() + "\n/ai config"
	}
	confirm, target := aiConsent(b)
	status := target + "\n" + aiHelp + "\nDirect (last 20, no preview): /ai summary " + confirm + " · /ai todos " + confirm
	if len(fields) < 2 {
		return nil, status
	}
	if fields[1] == "test" {
		if strings.Join(fields[2:], " ") != confirm {
			return nil, target + "\nFixed test prompt only. No chat data. /ai test " + confirm
		}
		return inference(b, ai.Prompt{}), ""
	}
	if scope == "" || c == nil {
		return nil, "Open an unlocked conversation first."
	}
	if fields[1] == "page" || fields[1] == "confirm" {
		if draft == nil || draft.scope != scope || draft.destination != b.Destination() || time.Now().After(draft.until) {
			return nil, "No matching preview. Use /ai preview again."
		}
		if fields[1] == "confirm" && strings.Join(fields[1:], " ") != confirm {
			return nil, status
		}
		p, err := draft.request.snapshot(scope, c)
		if err != nil || draft.content != sha256.Sum256([]byte(p.Transcript)) {
			return nil, "Preview changed. Review the messages again."
		}
		if fields[1] == "confirm" {
			return inference(b, p), ""
		}
		if len(fields) != 3 {
			return nil, "Use /ai page N."
		}
		page, _ := strconv.Atoi(fields[2])
		u.pendingAI = draft
		return nil, draft.preview(p.Transcript, page, target, confirm)
	}
	// Keep old fully qualified summary/todo commands. Invalid confirmations
	// remain status-only and never read any conversation text.
	legacy := fields[1] == "summary" || fields[1] == "todos"
	if legacy && strings.Join(fields[2:], " ") != confirm {
		return nil, status
	}
	args := fields[1:]
	if legacy {
		args = args[:1]
	} else if args[0] == "preview" {
		args = args[1:]
	}
	req, ok := parseAIRequest(args)
	if !ok {
		return nil, status
	}
	p, err := req.snapshot(scope, c)
	if err != nil {
		return nil, err.Error()
	}
	if legacy {
		return inference(b, p), ""
	}
	u.pendingAI = &assistantDraft{scope: scope, request: req, destination: b.Destination(), content: sha256.Sum256([]byte(p.Transcript)), until: time.Now().Add(2 * time.Minute)}
	return nil, u.pendingAI.preview(p.Transcript, 1, target, confirm)
}

func (d *assistantDraft) preview(transcript string, page int, target, confirm string) string {
	const size = 320
	body := []rune(transcript)
	pages := (len(body) + size - 1) / size
	if page < 1 || page > pages {
		return fmt.Sprintf("Use /ai page 1..%d.", pages)
	}
	chunk := string(body[(page-1)*size : min(page*size, len(body))])
	return fmt.Sprintf("Local %s preview %d/%d · /ai page N\n%s\n%s\nCheck redactions before sharing. /ai %s", d.request.task, page, pages, chunk, target, confirm)
}

func inference(b ai.Backend, p ai.Prompt) func(context.Context) string {
	return func(ctx context.Context) string {
		var text string
		var err error
		if p.Transcript == "" {
			err = ai.Probe(ctx, b.Provider)
			if err == nil {
				return "AI connection test succeeded."
			}
		} else {
			text, err = ai.Run(ctx, b.Provider, p)
		}
		switch err {
		case nil:
			return "AI (" + b.Name + ", verify): " + text
		case context.Canceled, context.DeadlineExceeded:
			return "AI timed out or was cancelled."
		default:
			return err.Error()
		}
	}
}
