package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	bolt "go.etcd.io/bbolt"
)

func actor(t *testing.T) Remote {
	k, _, e := crypto.GenerateEd25519Key(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	id, e := peer.IDFromPrivateKey(k)
	if e != nil {
		t.Fatal(e)
	}
	return Remote{Self: id.String(), Sign: k}
}
func TestRelay(t *testing.T) {
	a, b, c := actor(t), actor(t), actor(t)
	db := filepath.Join(t.TempDir(), "relay")
	s, e := OpenService(db, [][2]string{{a.Self, b.Self}})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	server := httptest.NewTLSServer(s)
	defer server.Close()
	a.Peer = b.Self
	b.Peer = a.Self
	c.Peer = a.Self
	for _, r := range []*Remote{&a, &b, &c} {
		r.HTTP = server.Client()
		r.Origin = server.URL
	}
	ctx := context.Background()
	if _, e := c.Do(ctx, "list", Item{}); e == nil {
		t.Fatal("foreign read")
	}
	fake := b
	fake.Sign = c.Sign
	if _, e := fake.Do(ctx, "list", Item{}); e == nil {
		t.Fatal("forged identity")
	}
	for _, u := range []string{"http://127.0.0.1", "https://a/b", "https://a@b", "https://a?b", "https://a#fragment"} {
		if Endpoint(u) {
			t.Fatal("unsafe origin")
		}
	}
	untrusted := a
	untrusted.HTTP = NewTransport(nil, "")
	if _, e := untrusted.Do(ctx, "list", Item{}); e == nil {
		t.Fatal("untrusted server")
	}
	k, e := Generate()
	if e != nil {
		t.Fatal(e)
	}
	key := Keys{Remote: k.Public}
	plain := []byte("synthetic-private-plaintext-fixture")
	file := bytes.Repeat([]byte("private-body-123456"), 4096)
	i, e := key.Seal(a.Sign, a.Self, b.Self, fmt.Sprintf("%064x", 0), plain, file)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := k.Open(i, c.Self, b.Self); e == nil {
		t.Fatal("wrong signer")
	}
	if _, e := k.Open(i, a.Self, c.Self); e == nil {
		t.Fatal("wrong receiver")
	}
	wrong, _ := Generate()
	if _, e := wrong.Open(i, a.Self, b.Self); e == nil {
		t.Fatal("wrong key")
	}
	changed := i
	changed.Expiry--
	if _, e := k.Open(changed, a.Self, b.Self); e == nil {
		t.Fatal("expiry tamper")
	}
	for range 2 {
		if _, e := a.Do(ctx, "put", i); e != nil {
			t.Fatal(e)
		}
	}
	rows, e := b.Do(ctx, "list", Item{})
	if e != nil || len(rows) != 1 || len(rows[0].Blob) > 0 {
		t.Fatal("list, consent or duplicate", e)
	}
	if raw, e := k.Open(rows[0], a.Self, b.Self); e != nil || !bytes.Equal(raw, plain) {
		t.Fatal("header")
	}
	contents, e := b.Do(ctx, "get", Item{ID: i.ID})
	if e != nil || len(contents) != 1 {
		t.Fatal(e)
	}
	data, e := k.OpenFile(rows[0], contents[0].Blob)
	if e != nil || !bytes.Equal(data, file) {
		t.Fatal("body")
	}
	contents[0].Blob[0] ^= 1
	if _, e := k.OpenFile(rows[0], contents[0].Blob); e == nil {
		t.Fatal("tamper")
	}
	raw, e := os.ReadFile(db)
	if e != nil || bytes.Contains(raw, plain) || bytes.Contains(raw, file[:64]) {
		t.Fatal("plaintext")
	}
	q := request{Actor: b.Self, Other: a.Self, At: time.Now().Unix(), Nonce: fmt.Sprintf("%032x", 1), Op: "drop", Item: Item{ID: i.ID}}
	q.Signature, _ = b.Sign.Sign(q.signed())
	body, _ := json.Marshal(q)
	for _, code := range []int{200, 403} {
		res, e := server.Client().Post(b.Origin+"/v1", "application/json", bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != code {
			t.Fatal("replay", res.StatusCode)
		}
	}
	if _, e := b.Do(ctx, "get", Item{ID: i.ID}); e == nil {
		t.Fatal("body not removed")
	}
	for j := range 128 {
		id := fmt.Sprintf("%064x", j)
		v, e := key.Seal(a.Sign, a.Self, b.Self, id, plain, nil)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = a.Do(ctx, "put", v); e != nil {
			t.Fatal(e)
		}
	}
	extra, _ := key.Seal(a.Sign, a.Self, b.Self, fmt.Sprintf("%064x", 129), plain, nil)
	if _, e := a.Do(ctx, "put", extra); e == nil {
		t.Fatal("quota")
	}
	if e := s.db.Update(func(tx *bolt.Tx) error { return sweep(tx, time.Now().Add(Lifetime+time.Minute).Unix()) }); e != nil {
		t.Fatal(e)
	}
	if rows, e = b.Do(ctx, "list", Item{}); e != nil || len(rows) != 0 {
		t.Fatal("expiry")
	}
}
func TestNoHTTP(t *testing.T) {
	req := httptest.NewRequest("POST", "http://localhost/v1", nil)
	r := httptest.NewRecorder()
	new(Service).ServeHTTP(r, req)
	if r.Code != http.StatusForbidden {
		t.Fatal("HTTP fallback")
	}
}

func BenchmarkEnvelope(b *testing.B) {
	k, _, e := crypto.GenerateEd25519Key(rand.Reader)
	if e != nil {
		b.Fatal(e)
	}
	id, e := peer.IDFromPrivateKey(k)
	if e != nil {
		b.Fatal(e)
	}
	recipient, _ := Generate()
	sender := Keys{Remote: recipient.Public}
	for _, size := range []int{0, 512 << 10, 8 << 20} {
		b.Run(fmt.Sprintf("bytes-%d", size), func(b *testing.B) {
			body := make([]byte, size)
			label := fmt.Sprintf("%064x", 1)
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			for range b.N {
				i, e := sender.Seal(k, id.String(), "target", label, []byte("synthetic"), body)
				if e != nil {
					b.Fatal(e)
				}
				if _, e = recipient.Open(i, id.String(), "target"); e != nil {
					b.Fatal(e)
				}
				if size > 0 {
					if _, e = recipient.OpenFile(i, i.Blob); e != nil {
						b.Fatal(e)
					}
				}
			}
		})
	}
}

// Simulate losing only the response after bbolt committed. The new request
// has a new nonce and fresh sealed bytes, but the same delivery tag.
func TestLostReplyRestartExpiry(t *testing.T) {
	a, b := actor(t), actor(t)
	a.Peer, b.Peer = b.Self, a.Self
	path := filepath.Join(t.TempDir(), "queue")
	keys, _ := Generate()
	from := Keys{Remote: keys.Public}
	id := fmt.Sprintf("%064x", 42)
	payload := bytes.Repeat([]byte("fixture"), 1024)
	seal := func() Item {
		i, e := from.Seal(a.Sign, a.Self, b.Self, id, []byte("offer"), payload)
		if e != nil {
			t.Fatal(e)
		}
		return i
	}
	start := func(drop bool) (*Service, func()) {
		s, e := OpenService(path, [][2]string{{a.Self, b.Self}})
		if e != nil {
			t.Fatal(e)
		}
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if drop {
				rec := httptest.NewRecorder()
				s.ServeHTTP(rec, r)
				if rec.Code != 200 {
					t.Error("not committed")
				}
				panic(http.ErrAbortHandler)
			}
			s.ServeHTTP(w, r)
		}))
		a.Origin, b.Origin = server.URL, server.URL
		a.HTTP, b.HTTP = server.Client(), server.Client()
		return s, func() { server.Close(); s.Close() }
	}
	ctx := context.Background()
	original := seal()
	_, stop := start(true)
	_, e := a.Do(ctx, "put", original)
	stop()
	if e == nil {
		t.Fatal("response was not lost")
	}
	s, stop := start(false)
	defer stop()
	ack, e := a.Do(ctx, "put", seal())
	if e != nil || len(ack) != 1 || !bytes.Equal(ack[0].Header, original.Header) {
		t.Fatal("not idempotent", e)
	}
	rows, e := b.Do(ctx, "list", Item{})
	if e != nil || len(rows) != 1 {
		t.Fatal("duplicate", e)
	}
	items, e := b.Do(ctx, "get", Item{ID: id})
	if e != nil || len(items) != 1 {
		t.Fatal("missing body")
	}
	body, e := keys.OpenFile(rows[0], items[0].Blob)
	if e != nil || !bytes.Equal(body, payload) {
		t.Fatal("wrong contents")
	}
	if e := s.db.Update(func(tx *bolt.Tx) error { return sweep(tx, original.Expiry) }); e != nil {
		t.Fatal(e)
	}
	if e := s.db.View(func(tx *bolt.Tx) error {
		for _, name := range []string{"headers", "bodies"} {
			if tx.Bucket([]byte(name)).Stats().KeyN != 0 {
				return ErrInvalid
			}
		}
		return nil
	}); e != nil {
		t.Fatal("expired content", e)
	}
}

func TestServiceCloseIdempotent(t *testing.T) {
	s, err := OpenService(filepath.Join(t.TempDir(), "relay"), [][2]string{{actor(t).Self, actor(t).Self}})
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	for _, err := range []error{s.Close(), <-closed, s.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.View(func(*bolt.Tx) error { return nil }); err != bolt.ErrDatabaseNotOpen {
		t.Fatal("relay database still open")
	}
}

func TestNonceBudgetPerSigner(t *testing.T) {
	a, b, c := actor(t), actor(t), actor(t)
	s, err := OpenService(filepath.Join(t.TempDir(), "relay"), [][2]string{{a.Self, b.Self}, {a.Self, c.Self}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server := httptest.NewTLSServer(s)
	defer server.Close()
	fill := func(actor string, count int) {
		t.Helper()
		if err := s.db.Update(func(tx *bolt.Tx) error {
			bucket := tx.Bucket([]byte("requests"))
			for i := range count {
				if err := bucket.Put([]byte(fmt.Sprintf("%s%032x", actor, i)), binary.BigEndian.AppendUint64(nil, uint64(time.Now().Unix()+121))); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(r Remote, peer string, full bool) {
		t.Helper()
		r.Peer, r.HTTP, r.Origin = peer, server.Client(), server.URL
		_, err := r.Do(t.Context(), "list", Item{})
		if full && (err == nil || err.Error() != "mailbox HTTP 429") || !full && err != nil {
			t.Fatalf("full=%v: %v", full, err)
		}
	}
	fill(a.Self, nonceLimit/2-1)
	list(a, b.Self, false)
	list(a, c.Self, true)
	list(b, a.Self, false)
	fill(b.Self, nonceLimit/2-1)
	list(c, a.Self, true)
	if err := s.db.Update(func(tx *bolt.Tx) error { return sweep(tx, time.Now().Unix()+180) }); err != nil {
		t.Fatal(err)
	}
	list(a, c.Self, false)
}
