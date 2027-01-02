package mailbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestEndpoint(t *testing.T) {
	for _, s := range []string{"https://mail.example", "https://127.0.0.1:1234", "https://[::1]:8443", "https://localhost"} {
		if !Endpoint(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"http://example.org", "https://", "https://x/", "https://x?", "https://x#", "https://x:", "https://x:0", "https://x:65536", "https://x:bad", "https://name:password@host", "https://#x", "https://a..b", "https://-host", "https://::1", "https://[fe80::1%25eth0]", "https://127.1", "https://[example]", "https://0.0.0.0", "https://x\ny"} {
		if Endpoint(s) {
			t.Fatal(s)
		}
	}
}

func TestPinnedMailboxTLS(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.TLS.Version != tls.VersionTLS13 {
			t.Error("wrong TLS version")
		}
		http.Redirect(w, r, "/never", http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	pin := SPKIPin(s.Certificate())
	if !ValidPin(pin) || ValidPin("") || ValidPin(pin+"=") || ValidPin(strings.ToLower(pin[:7])+"bad") {
		t.Fatal("pin validation")
	}
	a := actor(t)
	a.Origin = s.URL
	for _, tc := range []struct {
		pin   string
		roots *x509.CertPool
		want  error
	}{
		{pin, x509.NewCertPool(), ErrTLS},
		{SPKIPin(&x509.Certificate{}), roots, ErrPin},
		{pin, roots, HTTPError(307)},
	} {
		c := PinnedTransport(tc.pin, tc.roots)
		a.HTTP = c
		_, err := a.Do(t.Context(), "list", Item{})
		c.CloseIdleConnections()
		if !errors.Is(err, tc.want) {
			t.Fatal(err, tc.want)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("redirect followed or signed request leaked")
	}
}

type doFunc func(*http.Request) (*http.Response, error)

func (f doFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestMailboxHTTPBoundary(t *testing.T) {
	a := actor(t)
	a.Origin = "https://mail.example"
	synctest.Test(t, func(t *testing.T) {
		for _, limit := range []time.Duration{time.Second, requestTimeout * 2} {
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			start := time.Now()
			a.HTTP = doFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.Path != "/v1" {
					t.Fatal("wrong request")
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
			_, err := a.Do(ctx, "list", Item{})
			cancel()
			if err != context.DeadlineExceeded || time.Since(start) != min(limit, requestTimeout) {
				t.Fatal(err)
			}
		}
	})
	a.HTTP = doFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("private details") })
	if _, err := a.Do(t.Context(), "list", Item{}); err != ErrUnavailable {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Do(ctx, "list", Item{}); err != context.Canceled {
		t.Fatal(err)
	}
	a.HTTP = doFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	if _, err := a.Do(t.Context(), "list", Item{}); err != ErrInvalid {
		t.Fatal(err)
	}
}
