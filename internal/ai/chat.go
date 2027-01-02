package ai

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type chatAPI struct {
	endpoint, model, key string
	client               *http.Client
}

func chatBackend(name, model string) (Backend, error) {
	var base, keyEnv string
	switch name {
	case "deepseek":
		base, keyEnv = "https://api.deepseek.com", "DEEPSEEK_API_KEY"
	case "openai":
		base, keyEnv = "https://api.openai.com/v1", "OPENAI_API_KEY"
	case "qwen":
		base, keyEnv = "https://dashscope.aliyuncs.com/compatible-mode/v1", "DASHSCOPE_API_KEY"
	case "ollama":
		base = "http://127.0.0.1:11434/v1"
	case "compatible":
		base, keyEnv = os.Getenv("CHATCLI_AI_BASE_URL"), "CHATCLI_AI_API_KEY"
	}
	u, err := url.Parse(base)
	if err != nil || !validBase(u, base, name == "ollama") {
		return Backend{}, errors.New("Set CHATCLI_AI_BASE_URL to an HTTPS API base without credentials, query or fragment.")
	}
	if model == "" {
		model = os.Getenv("CHATCLI_AI_MODEL")
	}
	if !token(model, 128) || looksLikeCredential(model) {
		return Backend{}, errors.New("Set CHATCLI_AI_MODEL to the provider's model ID.")
	}
	if name == "ollama" && strings.Contains(strings.ToLower(model), "cloud") {
		return Backend{}, errors.New("Select a local Ollama model.")
	}
	var key string
	if keyEnv != "" {
		key = os.Getenv(keyEnv)
		if !token(key, 4096) || model == key || len(key) >= 8 && (strings.Contains(model, key) || strings.Contains(base, key)) {
			return Backend{}, errors.New("Missing or invalid " + keyEnv + ".")
		}
	}
	// Direct, single-request transport. Never forward chat text or credentials
	// to an environment proxy or follow a redirect (including 307/308).
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    8 * time.Second,
			DisableKeepAlives:      true,
			DisableCompression:     true,
			MaxResponseHeaderBytes: 32 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	api := &chatAPI{endpoint: strings.TrimSuffix(base, "/") + "/chat/completions", model: model, key: key, client: client}
	return Backend{Name: name, Target: u.Host, Model: model, Provider: api, route: api.endpoint}, nil
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

func modelID(s string) bool {
	return modelName.MatchString(s) && !strings.Contains(s, "://") && !looksLikeCredential(s)
}

func looksLikeCredential(s string) bool {
	lower := strings.ToLower(s)
	for _, p := range []string{"sk-", "sk_", "ghp_", "github_pat_", "xoxb-", "bearer "} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func token(s string, limit int) bool {
	if len(s) == 0 || len(s) > limit {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}

func validBase(u *url.URL, base string, local bool) bool {
	if !token(base, 512) || !local && u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(base, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	p := strings.TrimSuffix(u.Path, "/")
	return p == "" || p != "/" && path.Clean(p) == p
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (a *chatAPI) Complete(ctx context.Context, p Prompt) (string, error) {
	body, err := json.Marshal(struct {
		Model    string    `json:"model"`
		Messages []message `json:"messages"`
		Stream   bool      `json:"stream"`
	}{a.model, []message{{"system", p.Instruction}, {"user", p.Transcript}}, false})
	if err != nil {
		return "", ErrRequest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", ErrRequest
	}
	req.Header.Set("Content-Type", "application/json")
	if a.key != "" {
		req.Header.Set("Authorization", "Bearer "+a.key)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return "", ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return "", ErrAuth
	case http.StatusTooManyRequests:
		return "", ErrBusy
	default:
		if resp.StatusCode >= 500 {
			return "", ErrUnavailable
		}
		return "", ErrRequest
	}
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var result struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	if err != nil || len(b) > limit || json.Unmarshal(b, &result) != nil || len(result.Choices) == 0 {
		return "", ErrResponse
	}
	m := result.Choices[0].Message
	if m.Role != "assistant" || a.key != "" && strings.Contains(m.Content, a.key) {
		return "", ErrResponse
	}
	return m.Content, nil
}
