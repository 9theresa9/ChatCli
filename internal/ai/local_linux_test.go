package ai

import (
	"io"
	"strings"
	"testing"
)

func TestProcessBoundary(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "secret-key")
	for _, p := range []process{{"/usr/bin/llama-completion", "/m.gguf"}, {"/usr/bin/chatcli-ai", ""}} {
		cmd := p.command(t.Context(), Prompt{"summarize", "> private-text"})
		pipe, err := io.ReadAll(cmd.Stdin)
		args := strings.Join(cmd.Args, " ")
		meta := args + strings.Join(cmd.Env, " ")
		if err != nil || string(pipe) != "summarize\n> private-text\nAnswer:" || strings.Contains(meta, "private-text") || strings.Contains(meta, "secret-key") || cmd.Stderr != nil || cmd.Dir != "/" {
			t.Fatal("unsafe invocation")
		}
		if p.gguf != "" && (!strings.Contains(args, "--offline") || !strings.Contains(args, "--file /dev/stdin") || !strings.Contains(meta, "HOME=/dev/null")) {
			t.Fatal("offline options")
		}
		if p.gguf == "" && len(cmd.Args) != 1 {
			t.Fatal("unexpected cli arguments")
		}
	}
	var out output
	if _, err := out.Write(make([]byte, 8193)); err == nil || out.Len() != 0 {
		t.Fatal("output limit")
	}
	s, err := Run(t.Context(), process{exe: "/bin/cat"}, Prompt{"input", "data"})
	if err != nil || s != "input data Answer:" {
		t.Fatal(s, err)
	}
}

func TestProcessOversizedOutput(t *testing.T) {
	s, err := Run(t.Context(), process{exe: "/bin/cat"}, Prompt{"input", strings.Repeat("x", 8192)})
	if s != "" || err != ErrResponse {
		t.Fatal("misclassified oversized response", err)
	}
}
