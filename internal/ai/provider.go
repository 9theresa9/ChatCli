// Package ai runs a single explicitly requested inference. Providers receive
// only a bounded prompt, never a chat client, history store or tool callbacks.
package ai

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/textsafe"
)

type Prompt struct {
	Instruction, Transcript string
}

// Provider must honor cancellation and return no diagnostics containing user
// data. The caller treats the result as untrusted display text.
type Provider interface {
	Complete(context.Context, Prompt) (string, error)
}

type Backend struct {
	Name, Target, Model string
	Provider            Provider
	route               string
}

// Destination binds previews to the resolved route, including a custom base
// path or a local model path, without retaining credentials in the preview.
func (b Backend) Destination() [32]byte {
	return sha256.Sum256([]byte(strings.Join([]string{b.Name, b.Target, b.Model, b.route}, "\x00")))
}

// Config contains only the two choices that may be saved in a chat vault.
// Addresses, executable paths and credentials always come from the operator.
type Config struct {
	Provider, Model string
}

var (
	ErrOff         = errors.New("AI is off. Set CHATCLI_AI_PROVIDER before startup.")
	ErrAuth        = errors.New("AI credentials rejected. Check the API key and model access.")
	ErrBusy        = errors.New("AI rate limit or quota reached.")
	ErrRequest     = errors.New("AI request rejected. Check the endpoint and model.")
	ErrUnavailable = errors.New("AI provider unavailable. Check the connection or local installation.")
	ErrResponse    = errors.New("Invalid, empty or oversized AI response.")
)

// FromEnv resolves one backend with no fallback or network activity. A GGUF
// path was the original explicit opt-in, overridden by any named provider.
func FromEnv() (Backend, error) {
	return (Config{}).Resolve()
}

// Valid checks only the encrypted preferences. Do not look up executables
// or credentials under a conversation lock.
func (c Config) Valid() bool {
	switch c.Provider {
	case "", "off", "llama", "cli":
		return c.Model == ""
	case "openai", "deepseek", "ds", "qwen", "ollama", "compatible":
		return c.Model == "" || modelID(c.Model)
	}
	return false
}

// Resolve never falls back to a different provider. Explicit process-wide
// disable takes precedence over every saved choice.
func (c Config) Resolve() (Backend, error) {
	configured := os.Getenv("CHATCLI_AI_PROVIDER")
	if configured == "off" {
		return Backend{}, ErrOff
	}
	name := c.Provider
	if name == "" {
		name = configured
	}
	if !c.Valid() {
		return Backend{}, errors.New("Choose a provider and a model ID. Never enter credentials here.")
	}
	if name == "" && os.Getenv("CHATCLI_GGUF") != "" {
		name = "llama"
	}
	switch name {
	case "", "off":
		return Backend{}, ErrOff
	case "llama", "cli":
		return localBackend(name)
	case "ds":
		name = "deepseek"
	case "openai", "deepseek", "qwen", "ollama", "compatible":
	default:
		return Backend{}, errors.New("Unknown CHATCLI_AI_PROVIDER. See docs/assistant.md.")
	}
	return chatBackend(name, c.Model)
}

// Probe exercises the selected backend with fixed non-chat data. Never echo
// the provider's reply, even on a malformed response.
func Probe(ctx context.Context, provider Provider) error {
	text, err := Run(ctx, provider, Prompt{"Reply with exactly OK. Do not use tools.", "Connection test."})
	if err != nil {
		return err
	}
	if text != "OK" {
		return ErrResponse
	}
	return nil
}

// Run enforces the same deadline and display policy for every provider.
func Run(ctx context.Context, provider Provider, prompt Prompt) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s, err := provider.Complete(ctx, prompt)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	switch err {
	case nil:
	case ErrAuth, ErrBusy, ErrRequest, ErrResponse:
		return "", err
	default:
		return "", ErrUnavailable
	}
	s = strings.Join(strings.Fields(s), " ")
	if !textsafe.Printable(s, 4096) {
		return "", ErrResponse
	}
	return s, nil
}
