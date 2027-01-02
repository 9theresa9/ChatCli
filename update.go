package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Set only for release builds with -ldflags "-X main.version=v1.2.3".
var version = "dev"

const (
	latestRelease   = "https://api.github.com/repos/9theresa9/ChatCli/releases/latest"
	maxReleaseBytes = 256 << 10
)

func releaseTransport() *http.Transport {
	return &http.Transport{
		Proxy:                  nil,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		DisableCompression:     true,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		TLSHandshakeTimeout:    3 * time.Second,
		ResponseHeaderTimeout:  4 * time.Second,
	}
}

// Only canonical stable tags may be printed. Parse three bounded decimal
// components so e.g. v1.10.0 sorts above v1.9.0 on all platforms.
func releaseNumbers(tag string) ([3]int, bool) {
	var v [3]int
	if len(tag) < 6 || len(tag) > 30 || tag[0] != 'v' {
		return v, false
	}
	parts := strings.Split(tag[1:], ".")
	if len(parts) != len(v) {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || len(p) > 9 || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func checkUpdate(parent context.Context, local string, transport http.RoundTripper) (string, error) {
	if transport == nil {
		return "", errors.New("Missing release transport.")
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestRelease, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ChatCli-update-check")
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("Could not reach GitHub securely. Check your network and system certificates.")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "No public release found for ChatCli.", nil
	case http.StatusOK:
	default:
		return "", fmt.Errorf("GitHub release check failed (HTTP %d).", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("Could not read GitHub release data.")
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if len(data) > maxReleaseBytes || json.Unmarshal(data, &release) != nil || release.Draft || release.Prerelease {
		return "", errors.New("Invalid or oversized GitHub release data.")
	}
	latest, ok := releaseNumbers(release.Tag)
	if !ok {
		return "", errors.New("Expected a stable GitHub release tag such as v1.2.3.")
	}
	current, ok := releaseNumbers(local)
	if !ok {
		return "Local development build (version unknown). Latest release: " + release.Tag + ".", nil
	}
	switch slices.Compare(current[:], latest[:]) {
	case -1:
		return fmt.Sprintf("Update available: %s → %s. See https://github.com/9theresa9/ChatCli/releases/latest", local, release.Tag), nil
	case 0:
		return "ChatCli " + local + " is up to date.", nil
	default:
		return fmt.Sprintf("Local version %s is newer than the latest public release %s.", local, release.Tag), nil
	}
}
