// Command chatcli-mailbox serves opaque, expiring private deliveries over TLS.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/9theresa9/ChatCli/internal/mailbox"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	var cfg config
	flag.StringVar(&cfg.listen, "listen", "", "explicit IP:port for HTTPS")
	flag.StringVar(&cfg.data, "data", "", "existing private data directory (absolute path)")
	flag.StringVar(&cfg.cert, "cert", "", "TLS certificate chain PEM")
	flag.StringVar(&cfg.key, "key", "", "TLS private key PEM")
	flag.StringVar(&cfg.pairs, "pairs", "", "JSON array of authorized device pairs")
	check := flag.Bool("check", false, "validate configuration and print the server SPKI pin without starting")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	cert, pairs, err := cfg.load()
	if err != nil {
		return err
	}
	if *check {
		fmt.Println(mailbox.SPKIPin(cert.Leaf))
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	svc, err := mailbox.OpenService(filepath.Join(cfg.data, "mailbox.db"), pairs)
	if err != nil {
		return fmt.Errorf("open mailbox storage: %w", err)
	}
	defer func() { err = errors.Join(err, svc.Close()) }()
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return serve(ctx, ln, server(cert, svc), 10*time.Second)
}

func server(cert tls.Certificate, handler http.Handler) *http.Server {
	return &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/healthz" && r.TLS != nil {
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			handler.ServeHTTP(w, r)
		}),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
		// net/http otherwise logs remote addresses and handshake details.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}

// ServeTLS owns the listener. Wait for draining before the caller closes bbolt.
func serve(ctx context.Context, ln net.Listener, srv *http.Server, grace time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- srv.ServeTLS(ln, "", "") }()
	select {
	case err := <-done:
		return errors.Join(err, srv.Close())
	case <-ctx.Done():
	}
	drain, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	err := srv.Shutdown(drain)
	if err != nil {
		err = errors.Join(err, srv.Close())
	}
	if e := <-done; !errors.Is(e, http.ErrServerClosed) {
		err = errors.Join(err, e)
	}
	return err
}
