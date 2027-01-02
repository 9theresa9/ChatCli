package mailbox

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const requestTimeout = 25 * time.Second

var (
	ErrEndpoint    = errors.New("invalid HTTPS mailbox origin")
	ErrPin         = errors.New("invalid or mismatched mailbox SPKI pin")
	ErrTLS         = errors.New("mailbox TLS verification failed")
	ErrUnavailable = errors.New("mailbox unavailable")
)

type HTTPError int

func (e HTTPError) Error() string { return fmt.Sprintf("mailbox HTTP %d", int(e)) }

// Endpoint accepts an HTTPS origin only. No credentials, path, zone,
// query, fragment, ambiguous port or unbracketed IPv6 literal.
func Endpoint(origin string) bool {
	if len(origin) > 256 {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || origin != "https://"+u.Host || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Is6() == strings.HasPrefix(u.Host, "[") && !ip.IsUnspecified() && !ip.IsMulticast()
	}
	if strings.ContainsAny(u.Host, "[]") || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func SPKIPin(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return "sha256/" + base64.StdEncoding.EncodeToString(sum[:])
}

func ValidPin(pin string) bool {
	raw, ok := strings.CutPrefix(pin, "sha256/")
	if !ok || len(raw) != 44 {
		return false
	}
	digest, err := base64.StdEncoding.Strict().DecodeString(raw)
	return err == nil && len(digest) == sha256.Size
}

func NewTransport() *http.Client {
	t := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS13},
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 20 * time.Second,
		MaxResponseHeaderBytes: 8192, DisableCompression: true, IdleConnTimeout: 20 * time.Second,
	}
	return &http.Client{Transport: t, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// PinnedTransport uses an independent connection pool per subscription.
// A pin adds a check after normal chain, expiry and hostname verification.
func PinnedTransport(pin string, roots *x509.CertPool) *http.Client {
	c := NewTransport()
	cfg := c.Transport.(*http.Transport).TLSClientConfig
	cfg.RootCAs = roots
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || SPKIPin(cs.PeerCertificates[0]) != pin {
			return ErrPin
		}
		return nil
	}
	return c
}

// Never return URLs, certificate details or remote-controlled error bodies.
func transportError(ctx context.Context, err error) error {
	var cert *tls.CertificateVerificationError
	var badRecord tls.RecordHeaderError
	var timeout net.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		return context.DeadlineExceeded
	case errors.Is(err, ErrPin):
		return ErrPin
	case errors.As(err, &cert) || errors.As(err, &badRecord):
		return ErrTLS
	default:
		return ErrUnavailable
	}
}
