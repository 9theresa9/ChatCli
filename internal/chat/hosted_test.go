package chat

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

func TestMailboxAttachmentDecisionReplay(t *testing.T) {
	a := mailNode(t, t.TempDir(), "sender")
	b := mailNode(t, t.TempDir(), "receiver")
	relay, err := mailbox.OpenService(filepath.Join(t.TempDir(), "relay"), [][2]string{{a.Self(), b.Self()}})
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	server := httptest.NewTLSServer(relay)
	defer server.Close()
	side := func(n, peer *Client) exchange {
		keys, err := mailbox.Generate()
		if err != nil {
			t.Fatal(err)
		}
		sub := &subscription{ctx: t.Context(), consent: consent{Keys: keys}}
		remote := mailbox.Remote{Self: n.Self(), Peer: peer.Self(), Sign: n.office.key, Origin: server.URL, HTTP: server.Client()}
		return exchange{sub, remote, nil}
	}
	sender, receiver := side(a, b), side(b, a)
	sender.Keys.Remote = receiver.Keys.Public
	receiver.Keys.Remote = sender.Keys.Public
	list := func(x exchange) []mailbox.Item {
		items, err := x.remote.Do(t.Context(), "list", mailbox.Item{})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	for _, tc := range []struct {
		name, result string
		badDigest    bool
	}{
		{"bad.bin", "cancel", true}, {"bad.png", "cancel", false}, {"good.txt", "done", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := func() *transfer.Hub {
				h := transfer.Archived(b.dir, b.vault, false)
				if err := h.Focus(a.Self()); err != nil {
					t.Fatal(err)
				}
				return h
			}
			receiver.files = open()
			data := make([]byte, transfer.Chunk+1)
			p := transfer.Packet{ID: randomID(), Op: "offer", Name: tc.name, Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
			if tc.badDigest {
				data[0]++
			}
			if _, err := sender.send(letter{Kind: "file", ID: p.ID, File: &p}, data); err != nil {
				t.Fatal(err)
			}
			items := list(receiver)
			if len(items) != 1 {
				t.Fatal("missing invitation")
			}
			if err := b.receiveLetter(receiver, items[0]); err != nil || !receiver.files.Incoming() {
				t.Fatal("offer", err)
			}
			receiver.files.Answer(1, true)
			// A corrupt relay response cannot decide the authenticated offer.
			if tc.result == "done" {
				bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req struct{ Nonce string }
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{
						"Nonce": req.Nonce,
						"Items": []mailbox.Item{{ID: items[0].ID, Blob: []byte("corrupt")}},
					})
				}))
				defer bad.Close()
				x := receiver
				x.remote.Origin, x.remote.HTTP = bad.URL, bad.Client()
				if err := b.receiveLetter(x, items[0]); !errors.Is(err, mailbox.ErrInvalid) {
					t.Fatal("relay corruption", err)
				}
				if answer, err := receiver.files.MailOffer(t.Context(), p); err != nil || answer != "accept" {
					t.Fatal("relay corruption changed consent", answer, err)
				}
			}
			// Force the first receipt to fail after decrypting the attachment.
			receiver.Keys.Remote = [32]byte{}
			err := b.receiveLetter(receiver, items[0])
			receiver.Keys.Remote = sender.Keys.Public
			if err == nil || len(list(receiver)) != 1 || receiver.files.Incoming() {
				t.Fatal("lost relay copy or recreated invitation")
			}
			receiver.files = open()
			if err := b.receiveLetter(receiver, items[0]); err != nil || receiver.files.Incoming() || len(list(receiver)) != 0 {
				t.Fatal("receipt retry", err)
			}
			replies := list(sender)
			if len(replies) != 1 || replies[0].ID != (letter{Kind: tc.result, ID: p.ID}).tag(sender.Keys.Public) {
				t.Fatal("wrong receipt", tc.result)
			}
			if _, err := sender.remote.Do(t.Context(), "drop", replies[0]); err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := b.vault.View(func(tx *history.Tx) error {
		count, err := tx.FileCount(a.Self())
		if err != nil || count != 1 {
			return history.ErrLocked
		}
		info, err := tx.Info(a.Self(), 1)
		if err != nil || info.Name != "good.txt" {
			return history.ErrLocked
		}
		return nil
	}); err != nil {
		t.Fatal("unexpected archive", err)
	}
}
