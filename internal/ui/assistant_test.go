package ui

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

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
func TestAssistantConfirmation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	history := func() []string { t.Fatal("unexpected chat access"); return nil }
	for _, line := range []string{"/ai", "/ai summary", "/ai todos yes", "/ai unknown confirm", "/ai summary confirm extra"} {
		if got, ok := assistant(t.Context(), line, history); !ok || got != aiUsage {
			t.Fatal(line, got)
		}
	}
	if _, ok := assistant(ctx, "/ai todos confirm", history); !ok {
		t.Fatal("cancelled")
	}
	if _, ok := assistant(t.Context(), "/other", history); ok {
		t.Fatal("wrong command")
	}
}
func TestAssistantBoundaries(t *testing.T) {
	rows := append([]string{"old"}, strings.Fields(strings.Repeat("private-text ", 20))...)
	prompt := assistantPrompt("todos", rows)
	if strings.Contains(prompt, "old") || strings.Count(prompt, "private-text") != 20 || !strings.Contains(prompt, "action items") {
		t.Fatal("selection")
	}
	if assistantPrompt("summary", nil) != "" || assistantPrompt("summary", []string{strings.Repeat("a", 8193)}) != "" {
		t.Fatal("limits")
	}
	cmd := completion(t.Context(), "/usr/bin/llama-completion", "/m.gguf", prompt)
	pipe, e := io.ReadAll(cmd.Stdin)
	args := strings.Join(cmd.Args, " ")
	if e != nil || string(pipe) != prompt || strings.Contains(args+strings.Join(cmd.Env, " "), "private-text") || !strings.Contains(args, "--offline") || !strings.Contains(args, "--file /dev/stdin") || cmd.Stderr != nil {
		t.Fatal("unsafe invocation")
	}
	var out completionOutput
	if _, err := out.Write(make([]byte, 8193)); err == nil || out.Len() != 0 {
		t.Fatal("output limit")
	}
}
