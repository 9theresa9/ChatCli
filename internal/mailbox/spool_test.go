package mailbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func actor(t *testing.T) (string, crypto.PrivKey) {
	t.Helper()
	k, _, e := crypto.GenerateEd25519Key(nil)
	if e != nil {
		t.Fatal(e)
	}
	id, e := peer.IDFromPrivateKey(k)
	if e != nil {
		t.Fatal(e)
	}
	return id.String(), k
}

func TestSpoolBoundaries(t *testing.T) {
	vault, e := history.Create(filepath.Join(t.TempDir(), "helper.db"), []byte("test passphrase"), nil)
	if e != nil {
		t.Fatal(e)
	}
	defer vault.Close()
	a, key := actor(t)
	b, _ := actor(t)
	c, _ := actor(t)
	receiver, e := Generate()
	if e != nil {
		t.Fatal(e)
	}
	sender := Keys{Remote: receiver.Public}
	body := bytes.Repeat([]byte("test payload"), chunk)
	item, e := sender.Seal(key, a, b, strings.Repeat("f", 64), []byte("letter"), body)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = exchange(vault, a, b, "put", item); !errors.Is(e, ErrInvalid) {
		t.Fatal("unauthorized put", e)
	}
	if e = vault.Update(func(tx *history.Tx) error { return Permit(tx, b, a, true) }); e != nil {
		t.Fatal(e)
	}
	if _, e = exchange(vault, b, a, "put", item); !errors.Is(e, ErrInvalid) {
		t.Fatal("spoofed author", e)
	}
	item.Blob[0] ^= 1
	if _, e = exchange(vault, a, b, "put", item); !errors.Is(e, ErrInvalid) {
		t.Fatal("corrupt body", e)
	}
	item.Blob[0] ^= 1
	for range 2 {
		if out, e := exchange(vault, a, b, "put", item); e != nil || len(out) != 1 || out[0].Blob != nil {
			t.Fatal("put", e)
		}
	}
	if _, e = exchange(vault, c, a, "list", Item{}); !errors.Is(e, ErrInvalid) {
		t.Fatal("third device read", e)
	}
	if out, e := exchange(vault, b, a, "list", Item{}); e != nil || len(out) != 1 || out[0].Blob != nil {
		t.Fatal("duplicate", e)
	}
	if out, e := exchange(vault, b, a, "get", Item{ID: item.ID}); e != nil || len(out) != 1 || !bytes.Equal(out[0].Blob, item.Blob) {
		t.Fatal("get", e)
	}
	if e = vault.Update(func(tx *history.Tx) error {
		rows, e := prune(tx, prefix(a, b), item.Expiry)
		if e != nil || len(rows) != 0 {
			return ErrInvalid
		}
		return nil
	}); e != nil {
		t.Fatal("expiry", e)
	}
	if out, e := exchange(vault, b, a, "list", Item{}); e != nil || len(out) != 0 {
		t.Fatal("expired item", e)
	}
	if _, e = exchange(vault, a, b, "put", item); e != nil {
		t.Fatal(e)
	}
	if e = vault.Update(func(tx *history.Tx) error { return Forget(tx, a) }); e != nil {
		t.Fatal(e)
	}
	if _, e = exchange(vault, b, a, "list", Item{}); !errors.Is(e, ErrInvalid) {
		t.Fatal("revocation", e)
	}
	if e = vault.Update(func(tx *history.Tx) error { return Permit(tx, a, b, true) }); e != nil {
		t.Fatal(e)
	}
	if out, e := exchange(vault, b, a, "list", Item{}); e != nil || len(out) != 0 {
		t.Fatal("old copies restored", e)
	}
	if e = vault.Update(func(tx *history.Tx) error {
		rows := make([]entry, 128)
		for i := range rows {
			rows[i].Item = Item{Expiry: item.Expiry, ID: fmt.Sprintf("%064x", i)}
		}
		return tx.Put(prefix(a, b), rows)
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = exchange(vault, a, b, "put", item); !errors.Is(e, ErrFull) {
		t.Fatal("quota", e)
	}
}

func TestLinkCancellationAndFraming(t *testing.T) {
	link := NewLink("self", "peer")
	tag := RouteTag("a", "b", "peer")
	other := strings.Repeat("a", 52)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := link.Do(ctx, other, "list", Item{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := link.Receive(nil, "peer", &Frame{Seq: 1, Route: tag, Last: true, Offset: 1, Data: []byte("wrong offset")}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := link.Receive(nil, "peer", &Frame{Seq: 1, Route: tag, Last: true, Data: make([]byte, chunk+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := link.Receive(nil, "peer", &Frame{Seq: 2, Route: tag, Reply: true, Last: true, Data: []byte("late reply")}); err != nil {
		t.Fatal(err)
	}
	link.Close()
	link.Close()
	if _, err := link.Do(t.Context(), other, "list", Item{}); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
}

func TestRelayRouting(t *testing.T) {
	a, b, h := "sender", "recipient", "helper"
	tag := RouteTag(a, b, h)
	if tag != RouteTag(b, a, h) || tag == RouteTag(a, b, "other") || tag == RouteTag(a, h, b) {
		t.Fatal("wrong route binding")
	}
	link := NewLink(h, a)
	if err := link.Receive(nil, b, &Frame{Seq: 1, Route: tag, Last: true, Data: []byte("request")}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unexpected link identity")
	}
}

func TestBoundedRelayReply(t *testing.T) {
	var r response
	for _, n := range []int{0, maxItems, maxItems + 1} {
		data := "{\"Items\":[" + strings.TrimSuffix(strings.Repeat("{},", n), ",") + "]}"
		err := json.Unmarshal([]byte(data), &r)
		if (n > maxItems) != (err != nil) || len(r.Items) > maxItems {
			t.Fatal(n, err)
		}
	}
}

func TestRelayWithdrawalAndUsage(t *testing.T) {
	vault, err := history.Create(filepath.Join(t.TempDir(), "test.db"), []byte("test passphrase"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer vault.Close()
	a, signer := actor(t)
	b, _ := actor(t)
	c, _ := actor(t)
	if err = vault.Update(func(tx *history.Tx) error { return Permit(tx, a, b, true) }); err != nil {
		t.Fatal(err)
	}
	keys, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	sender := Keys{Remote: keys.Public}
	until := time.Now().Add(time.Hour).Unix()
	item, err := sender.SealUntil(signer, a, b, strings.Repeat("a", 64), []byte("sealed"), nil, until)
	if err != nil || item.Expiry != until || !item.Verify(a, b) {
		t.Fatal("expiry signature", err)
	}
	if _, err = sender.SealUntil(signer, a, b, item.ID, nil, nil, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired")
	}
	if _, err = exchange(vault, a, b, "put", item); err != nil {
		t.Fatal(err)
	}
	if _, err = exchange(vault, c, b, "withdraw", item); !errors.Is(err, ErrInvalid) {
		t.Fatal("unrelated actor")
	}
	if _, err = exchange(vault, b, a, "withdraw", item); err != nil {
		t.Fatal(err)
	}
	u, err := Usage(vault, a, b)
	if err != nil || !strings.HasPrefix(u[0], "1/128") || !strings.HasPrefix(u[1], "0/128") {
		t.Fatal(u, err)
	}
	for range 2 {
		if _, err = exchange(vault, a, b, "withdraw", Item{ID: item.ID}); err != nil {
			t.Fatal(err)
		}
	}
	u, err = Usage(vault, a, b)
	if err != nil || !strings.HasPrefix(u[0], "0/128") {
		t.Fatal(u, err)
	}
	if _, err = Usage(vault, b, c); !errors.Is(err, ErrInvalid) {
		t.Fatal("unapproved pair")
	}
}
