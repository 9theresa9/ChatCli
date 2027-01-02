package ai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAssistantRedaction(t *testing.T) {
	for _, s := range []string{"password = value with spaces", "验证码：1234", `"API_KEY": "sensitive"`, "sk-important", "user@example.org", "https://example.org/private", "Bearer xyz", "18912345678", "192.168.0.1:8000", strings.Repeat("A", 52)} {
		if got := Redact("Hello " + s); got != "Hello [redacted]" {
			t.Errorf("redaction: %q", got)
		}
	}
}

func TestAssistantProbeAndDestination(t *testing.T) {
	api := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), "Connection test.") || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Error("missing probe")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	})
	if err := Probe(context.Background(), api); err != nil {
		t.Fatal(err)
	}
	b, _ := FromEnv()
	t.Setenv("CHATCLI_AI_BASE_URL", "https://"+b.Target+"/changed")
	b2, err := FromEnv()
	if err != nil || b.Destination() == b2.Destination() {
		t.Fatal("path not bound")
	}
	for _, model := range []string{"sk-private", "https://example.org", "test-secret", "token=abc"} {
		if _, err := (Config{Provider: "compatible", Model: model}).Resolve(); err == nil {
			t.Fatal("credential-shaped model accepted")
		}
	}
	t.Setenv("CHATCLI_AI_PROVIDER", "off")
	if _, err := (Config{Provider: "ollama", Model: "local"}).Resolve(); err != ErrOff {
		t.Fatal("operator override lost")
	}
}
