package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/mailbox"
)

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) config {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := config{listen: "127.0.0.1:8443", data: dir, cert: filepath.Join(dir, "cert"), key: filepath.Join(dir, "key"), pairs: filepath.Join(dir, "pairs")}
	var pair [2]string
	for i := range pair {
		b, _, err := identity.Simulation()
		if err != nil {
			t.Fatal(err)
		}
		pair[i] = b.Self.String()
	}
	raw, err := json.Marshal([][2]string{pair})
	if err != nil {
		t.Fatal(err)
	}
	write(t, c.pairs, raw)
	pub, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(42), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, k)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	write(t, c.cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	write(t, c.key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	return c
}

func TestServerConfig(t *testing.T) {
	c := fixture(t)
	_, pairs, err := c.load()
	if err != nil || len(pairs) != 1 {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.data, "mailbox.db")); !os.IsNotExist(err) {
		t.Fatal("validation created storage")
	}
	reject := func(cfg config) {
		t.Helper()
		if _, _, e := cfg.load(); e == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	for _, addr := range []string{"", ":8443", "host:443", "127.0.0.1:0", "224.0.0.1:8080", "[::1]:65536"} {
		bad := c
		bad.listen = addr
		reject(bad)
	}
	bad := c
	bad.data = "."
	reject(bad)
	bad = c
	bad.key = fixture(t).key
	reject(bad)
	if runtime.GOOS != "windows" {
		bad = c
		bad.data = filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(c.data, bad.data); err != nil {
			t.Fatal(err)
		}
		reject(bad)
		for _, path := range []string{c.data, c.key, c.pairs} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, info.Mode().Perm()|0044); err != nil {
				t.Fatal(err)
			}
			reject(c)
			if err := os.Chmod(path, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, input := range []string{"null", "[]", "[] []", "[[1,2]]", "[[\"a\"]]", "[[\"" + pairs[0][0] + "\",\"" + pairs[0][1] + "\",\"extra\"]]"} {
		write(t, c.pairs, []byte(input))
		reject(c)
	}
}

func TestServeTLSShutdown(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "drain"
		if force {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			cert, _, err := cfg.load()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started := make(chan struct{})
			stopping := make(chan struct{})
			finished := make(chan struct{})
			srv := server(cert, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				defer close(finished)
				if force {
					<-r.Context().Done()
					return
				}
				<-stopping
				w.WriteHeader(http.StatusAccepted)
			}))
			srv.RegisterOnShutdown(func() { close(stopping) })
			if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
				t.Fatal("missing HTTP bounds")
			}
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			defer srv.Close()
			grace := 2 * time.Second
			if force {
				grace = time.Millisecond
			}
			done := make(chan error, 1)
			go func() { done <- serve(ctx, ln, srv, grace) }()
			roots := x509.NewCertPool()
			roots.AddCert(cert.Leaf)
			client := mailbox.NewTransport(roots, mailbox.SPKIPin(cert.Leaf))
			client.Timeout = 3 * time.Second
			defer client.CloseIdleConnections()
			origin := "https://" + ln.Addr().String()
			res, err := client.Get(origin + "/healthz")
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil || res.StatusCode != 204 || len(body) != 0 || res.Header.Get("Cache-Control") != "no-store" {
				t.Fatal("health")
			}
			result := make(chan int, 1)
			go func() {
				resp, e := client.Get(origin + "/inflight")
				if e != nil {
					result <- 0
					return
				}
				resp.Body.Close()
				result <- resp.StatusCode
			}()
			select {
			case <-started:
				cancel()
			case <-time.After(4 * time.Second):
				t.Fatal("handler never started")
			}
			select {
			case err := <-done:
				if force && !errors.Is(err, context.DeadlineExceeded) || !force && err != nil {
					t.Fatal(err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("unbounded shutdown")
			}
			if status := <-result; !force && status != http.StatusAccepted {
				t.Fatal("interrupted request")
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("handler still active")
			}
		})
	}
}

func TestCheckRejectsAliasedDatabase(t *testing.T) {
	c := fixture(t)
	db := filepath.Join(c.data, "mailbox.db")
	target := filepath.Join(t.TempDir(), "other")
	write(t, target, nil)
	if runtime.GOOS != "windows" {
		if err := os.Link(target, db); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.load(); err == nil {
			t.Fatal("hard link accepted")
		}
		if err := os.Remove(db); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, db); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.load(); err == nil {
			t.Fatal("symbolic link accepted")
		}
	}
}
