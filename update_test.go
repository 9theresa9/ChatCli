package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type releaseMock func(*http.Request) (*http.Response, error)

func (f releaseMock) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReleaseTransport(t *testing.T) {
	tr := releaseTransport()
	if tr.Proxy != nil || tr.TLSClientConfig == nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.MinVersion < tls.VersionTLS12 || !tr.DisableCompression || tr.MaxResponseHeaderBytes <= 0 || tr.TLSHandshakeTimeout <= 0 || tr.ResponseHeaderTimeout <= 0 {
		t.Fatal("unsafe release transport")
	}
	for _, tag := range []string{"", "1.2.3", "V1.2.3", "v1.2", "v1.2.3.4", "v-1.0.0", "v1.0.+1", "v1.00.2", "v0.0.0-rc1", "v9999999999.1.2", "v1.0.0\n"} {
		if _, ok := releaseNumbers(tag); ok {
			t.Fatal("accepted", tag)
		}
	}
	if _, ok := releaseNumbers("v0.0.0"); !ok {
		t.Fatal("stable tag")
	}
}

func TestUpdateCheck(t *testing.T) {
	const valid = `{"tag_name":"v1.10.0","body":"private","assets":[{"url":"http://example.invalid"}]}`
	for _, tc := range []struct {
		local      string
		status     int
		data, want string
	}{
		{"v1.9.3", 200, valid, "Update available"},
		{"v1.10.0", 200, valid, "up to date"},
		{"v2.0.0", 200, valid, "newer"},
		{"dev\x1bprivate", 200, valid, "version unknown"},
		{"dev", 404, "private", "No public release"},
		{"dev", 302, "private", ""},
		{"dev", 429, "private", ""},
		{"dev", 200, `{"tag_name":"v1.0.0\u001bprivate"}`, ""},
		{"dev", 200, `{"tag_name":"v1.0.0","draft":true}`, ""},
		{"dev", 200, `{"tag_name":"v1.0.0","prerelease":true}`, ""},
		{"dev", 200, valid + "{}", ""},
		{"dev", 200, valid + strings.Repeat(" ", maxReleaseBytes), ""},
	} {
		calls := 0
		mock := releaseMock(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.String() != "https://api.github.com/repos/9theresa9/ChatCli/releases/latest" || r.Method != "GET" || r.Body != nil || r.Header.Get("User-Agent") != "ChatCli-update-check" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Fatal("unexpected request")
			}
			if d, ok := r.Context().Deadline(); !ok || time.Until(d) > 6*time.Second {
				t.Fatal("missing timeout")
			}
			h := make(http.Header)
			h.Set("Location", "https://example.invalid/private")
			return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.data))}, nil
		})
		out, err := checkUpdate(t.Context(), tc.local, mock)
		if calls != 1 || (err != nil) != (tc.want == "") || !strings.Contains(out, tc.want) || strings.Contains(out, "private") || err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal(tc.status, out, err)
		}
	}
}

func TestUpdateCancellationAndErrors(t *testing.T) {
	if _, err := checkUpdate(t.Context(), "dev", nil); err == nil {
		t.Fatal("nil transport used default")
	}
	mock := releaseMock(func(*http.Request) (*http.Response, error) { return nil, errors.New("private network details") })
	if _, err := checkUpdate(t.Context(), "dev", mock); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mock = func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	if _, err := checkUpdate(ctx, "dev", mock); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRejectUpdateArguments(t *testing.T) {
	previous := os.Args
	defer func() { os.Args = previous }()
	os.Args = []string{"chatcli", "update-check", "https://example.invalid"}
	if err := start(); err == nil || !strings.Contains(err.Error(), "Usage") {
		t.Fatal(err)
	}
}
