package chat

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/mailbox"
)

// Only the initial consent exchange may use a direct session. Each later
// phase runs with the other client shut down and discovery disabled.
func TestPinnedOfflineMailbox(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	pin := mailbox.SPKIPin(server.Certificate())
	open := func(dir string) *Client {
		t.Helper()
		n, err := Open(Config{Dir: dir, Pass: []byte("test passphrase"), MailboxRoots: roots})
		checkRoom(t, err)
		t.Cleanup(n.Close)
		return n
	}
	da, db := t.TempDir(), t.TempDir()
	a, b := open(da), open(db)
	aid, bid := a.Self(), b.Self()
	path := filepath.Join(t.TempDir(), "mailbox.db")
	relay, err := mailbox.OpenService(path, [][2]string{{aid, bid}})
	checkRoom(t, err)
	t.Cleanup(func() { checkRoom(t, relay.Close()) })
	mux.Handle("/v1", relay)
	linkMail(t, a, b)
	if !strings.Contains(a.Mailbox([]string{"on", server.URL, "broken"}), "Invalid SPKI") || a.office.advertise(bid) != nil {
		t.Fatal("bad pin accepted")
	}
	for _, n := range []*Client{a, b} {
		if !strings.Contains(n.Mailbox([]string{"on", server.URL, pin}), "requested") {
			t.Fatal("missing consent")
		}
	}
	eventuallyRoom(t, func() bool { return a.MailboxHint() == "Mailbox enabled" && b.MailboxHint() == "Mailbox enabled" })
	checkRoom(t, b.Shutdown())
	waitIdle(t, a)
	const secret = "secret body including a reply snippet"
	if msg := a.Send(secret); msg != "" {
		t.Fatal(msg)
	}
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Queued" })
	checkRoom(t, a.Shutdown())
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(secret)) {
		t.Fatal("unsafe relay storage", err)
	}

	b = open(db)
	// Simulate a paused terminal with no room for transient notices.
	for range cap(b.events) {
		select {
		case b.events <- Event{Kind: Notice}:
		default:
		}
	}
	if !b.SelectPeer(aid) || !strings.Contains(b.Mailbox(nil), pin) || b.Current() != nil {
		t.Fatal("pinned consent lost")
	}
	eventuallyRoom(t, func() bool { return len(b.Recent(1)) == 1 })
	if row := b.Recent(1)[0]; row.Sent || row.Text != secret || b.Chats()[0].Unread != 1 {
		t.Fatal("wrong delivery")
	}
	// Wait for the recipient's signed delivery receipt and drop to commit.
	reader := mailbox.Remote{Self: bid, Peer: aid, Sign: b.office.key, Origin: server.URL, HTTP: server.Client()}
	eventuallyRoom(t, func() bool {
		items, err := reader.Do(t.Context(), "list", mailbox.Item{})
		return err == nil && len(items) == 0
	})
	checkRoom(t, b.Shutdown())

	a = open(da)
	if !a.SelectPeer(bid) || a.Current() != nil {
		t.Fatal("unexpected direct session")
	}
	eventuallyRoom(t, func() bool { return a.Recent(1)[0].State == "Delivered" })
}

func TestMailboxIssue(t *testing.T) {
	for err, hint := range map[error]string{mailbox.ErrTLS: "certificate", mailbox.ErrPin: "pin", context.DeadlineExceeded: "timed out", mailbox.HTTPError(403): "device pair", mailbox.HTTPError(429): "quota", mailbox.ErrInvalid: "unverifiable", errors.New("private response"): "connectivity"} {
		if msg := mailboxIssue(err); !strings.Contains(msg, hint) || strings.Contains(msg, "private response") {
			t.Fatal(msg)
		}
	}
}
