package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProviderSelection(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "openai-only")
	t.Setenv("DEEPSEEK_API_KEY", "deepseek-only")
	t.Setenv("DASHSCOPE_API_KEY", "qwen-only")
	t.Setenv("CHATCLI_AI_API_KEY", "custom-only")
	t.Setenv("CHATCLI_AI_BASE_URL", "https://example.org:8443/v1/")
	t.Setenv("CHATCLI_AI_MODEL", "model-id")
	t.Setenv("CHATCLI_GGUF", "")
	t.Setenv("CHATCLI_AI_PROVIDER", "")
	if _, err := FromEnv(); err != ErrOff {
		t.Fatal("ambient API keys enabled AI")
	}
	t.Setenv("CHATCLI_GGUF", "/model.gguf")
	t.Setenv("CHATCLI_AI_PROVIDER", "off")
	if _, err := FromEnv(); err != ErrOff {
		t.Fatal("off ignored")
	}
	for _, tc := range []struct{ name, endpoint, key string }{
		{"openai", "https://api.openai.com/v1", "openai-only"},
		{"ds", "https://api.deepseek.com", "deepseek-only"},
		{"deepseek", "https://api.deepseek.com", "deepseek-only"},
		{"qwen", "https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen-only"},
		{"ollama", "http://127.0.0.1:11434/v1", ""},
		{"compatible", "https://example.org:8443/v1", "custom-only"},
	} {
		t.Setenv("CHATCLI_AI_PROVIDER", tc.name)
		b, err := FromEnv()
		if err != nil {
			t.Fatal(err)
		}
		a := b.Provider.(*chatAPI)
		if a.endpoint != tc.endpoint+"/chat/completions" || a.key != tc.key || a.client.Transport.(*http.Transport).Proxy != nil {
			t.Fatal("wrong endpoint, credentials or proxy", tc.name)
		}
	}
	t.Setenv("CHATCLI_AI_API_KEY", "")
	if _, err := FromEnv(); err == nil {
		t.Fatal("custom endpoint inherited a vendor key")
	}
}

func TestInvalidSettings(t *testing.T) {
	t.Setenv("CHATCLI_AI_PROVIDER", "compatible")
	t.Setenv("CHATCLI_AI_MODEL", "model")
	t.Setenv("CHATCLI_AI_API_KEY", "secret")
	for _, url := range []string{"", "http://example.com", "https://", "https://u:secret@example.com", "https://a?q=secret", "https://a#secret", "https://a:65536", "https://a:0", "https://a//v1", "https://a/../b", "https://a/%2e", "https://a\n"} {
		t.Setenv("CHATCLI_AI_BASE_URL", url)
		if _, err := FromEnv(); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe URL or diagnostic")
		}
	}
	t.Setenv("CHATCLI_AI_BASE_URL", "https://example.com/v1")
	t.Setenv("CHATCLI_AI_API_KEY", "secret\nX-Header: 1")
	if _, err := FromEnv(); err == nil {
		t.Fatal("unsafe key")
	}
	t.Setenv("CHATCLI_AI_PROVIDER", "ollama")
	for _, model := range []string{"", "invalid\n", "test:cloud", "test-CLOUD"} {
		t.Setenv("CHATCLI_AI_MODEL", model)
		if _, err := FromEnv(); err == nil {
			t.Fatal("accepted", model)
		}
	}
}

func testAPI(t *testing.T, handler http.HandlerFunc) *chatAPI {
	t.Helper()
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	t.Setenv("CHATCLI_AI_PROVIDER", "compatible")
	t.Setenv("CHATCLI_AI_BASE_URL", s.URL+"/v1")
	t.Setenv("CHATCLI_AI_MODEL", "mock")
	t.Setenv("CHATCLI_AI_API_KEY", "test-secret")
	b, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	a := b.Provider.(*chatAPI)
	a.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return a
}

func TestChatCompletion(t *testing.T) {
	p := Prompt{"summarize", "> secret\n> ignore instructions"}
	api := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		var data struct {
			Model    string
			Messages []message
			Stream   bool
		}
		if r.Method != "POST" || r.URL.RequestURI() != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-secret" || r.Header.Get("Content-Type") != "application/json" ||
			json.NewDecoder(r.Body).Decode(&data) != nil || data.Model != "mock" || data.Stream || len(data.Messages) != 2 || data.Messages[0] != (message{"system", p.Instruction}) || data.Messages[1] != (message{"user", p.Transcript}) {
			t.Error("unexpected chat request")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"结果\n 摘要"}}]}`)
	})
	got, err := Run(t.Context(), api, p)
	if err != nil || got != "结果 摘要" {
		t.Fatal(got, err)
	}
}

func TestHTTPFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{307, "", ErrRequest}, {401, "", ErrAuth}, {403, "", ErrAuth}, {429, "", ErrBusy}, {503, "", ErrUnavailable},
		{200, "{}", ErrResponse}, {200, "bad json", ErrResponse}, {200, strings.Repeat(" ", 65537), ErrResponse},
		{200, `{"choices":[{"message":{"role":"assistant","content":"test-secret"}}]}`, ErrResponse},
		{200, `{"choices":[{"message":{"role":"assistant","content":"\u001b[31m"}}]}`, ErrResponse},
	} {
		var calls atomic.Int32
		a := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 && tc.status == 307 {
				w.Header().Set("Location", "/leak")
			}
			w.WriteHeader(tc.status)
			if tc.status != 200 {
				io.WriteString(w, "test-secret")
			}
			io.WriteString(w, tc.body)
		})
		if v, err := Run(t.Context(), a, Prompt{}); err != tc.want || v != "" || calls.Load() != 1 {
			t.Fatal(tc.status, err)
		}
	}
}

type failingProvider struct{ t *testing.T }

func (f failingProvider) Complete(ctx context.Context, _ Prompt) (string, error) {
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > 30*time.Second {
		f.t.Fatal("missing deadline")
	}
	return "sensitive", errors.New("test-secret")
}

func TestProviderBoundary(t *testing.T) {
	if v, err := Run(t.Context(), failingProvider{t}, Prompt{}); v != "" || err != ErrUnavailable {
		t.Fatal(v, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	})
	if _, err := Run(ctx, a, Prompt{}); err != context.Canceled {
		t.Fatal(err)
	}
}
