package chat

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/mailbox"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

// Keep the authenticated envelope and corrupt only the helper's file bytes.
type badDownload struct{ relayTransport }

func (badDownload) Do(ctx context.Context, other, op string, item mailbox.Item) ([]mailbox.Item, error) {
	return []mailbox.Item{{ID: item.ID, Blob: []byte("corrupt")}}, nil
}

func TestMailboxAttachmentDecisionReplay(t *testing.T) {
	a := mailNode(t, t.TempDir(), "sender")
	b := mailNode(t, t.TempDir(), "receiver")
	helper := mailNode(t, t.TempDir(), "helper")
	connectRelay(t, a, helper)
	connectRelay(t, b, helper)
	if !strings.Contains(helper.Relay([]string{"allow", a.Self(), b.Self()}), "carry") {
		t.Fatal("authorization")
	}
	side := func(n, peer *Client) exchange {
		keys, err := mailbox.Generate()
		if err != nil {
			t.Fatal(err)
		}
		sub := &subscription{ctx: t.Context(), consent: consent{Keys: keys}}
		n.office.mu.Lock()
		defer n.office.mu.Unlock()
		return exchange{sub, peer.Self(), n.Self(), n.office.key, n.office.links[helper.Self()], nil, n.vault}

	}
	sender, receiver := side(a, b), side(b, a)
	sender.Keys.Remote = receiver.Keys.Public
	receiver.Keys.Remote = sender.Keys.Public
	list := func(x exchange) []mailbox.Item {
		items, err := x.link.Do(t.Context(), x.peer, "list", mailbox.Item{})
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
				x := receiver
				x.link = badDownload{receiver.link}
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
			if _, err := sender.link.Do(t.Context(), sender.peer, "drop", replies[0]); err != nil {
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

type fullHelper struct {
	relayTransport
	first string
}

func (h *fullHelper) Do(_ context.Context, _, op string, _ mailbox.Item) ([]mailbox.Item, error) {
	if h.first == "" {
		h.first = op
	}
	return nil, mailbox.ErrFull
}

func TestFullHelperWithdrawsFirst(t *testing.T) {
	n := mailNode(t, t.TempDir(), "sender")
	h := &fullHelper{}
	x := exchange{subscription: &subscription{ctx: t.Context(), slot: 2}, link: h, vault: n.vault}
	until := time.Now().Add(time.Hour).Unix()
	for range 8 {
		x.Copies = append(x.Copies, replica{Kind: "done", ID: randomID(), Copies: 1, Expiry: until})
	}
	x.Copies = append(x.Copies, replica{Kind: "text", ID: randomID(), Copies: 2, Done: true, Expiry: until})
	_ = x.syncCopies(false)
	if h.first != "withdraw" {
		t.Fatal("cleanup starved", h.first)
	}
}
