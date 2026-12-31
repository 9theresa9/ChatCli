package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/libp2p/go-libp2p/core/crypto"
	"io"
	"net/http"
	"net/url"
	"time"
)

const maxWire = 12 << 20

type request struct {
	Actor, Other, Op, Nonce string
	At                      int64
	Item                    Item
	Signature               []byte
}

func (r request) signed() []byte {
	r.Signature = nil
	r.Item.Blob = nil
	b, _ := json.Marshal(r)
	return append([]byte("ChatCli/mailbox/1/request/"), b...)
}
func Endpoint(origin string) bool {
	u, e := url.Parse(origin)
	return e == nil && len(origin) <= 256 && u.Scheme == "https" && u.Hostname() != "" && origin == "https://"+u.Host && u.User == nil
}

type Remote struct {
	Origin, Self, Peer string
	Sign               crypto.PrivKey
	HTTP               *http.Client
}

func NewTransport() *http.Client {
	t := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13}, DisableCompression: true, IdleConnTimeout: 20 * time.Second}
	return &http.Client{Transport: t, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func (c Remote) Do(ctx context.Context, op string, item Item) ([]Item, error) {
	if !Endpoint(c.Origin) {
		return nil, errors.New("invalid HTTPS mailbox address")
	}
	var salt [16]byte
	rand.Read(salt[:])
	r := request{Actor: c.Self, Other: c.Peer, Op: op, At: time.Now().Unix(), Nonce: hex.EncodeToString(salt[:]), Item: item}
	sig, e := c.Sign.Sign(r.signed())
	if e != nil {
		return nil, e
	}
	r.Signature = sig
	data, e := json.Marshal(r)
	if e != nil {
		return nil, e
	}
	q, e := http.NewRequestWithContext(ctx, http.MethodPost, c.Origin+"/v1", bytes.NewReader(data))
	if e != nil {
		return nil, ErrInvalid
	}
	res, e := c.HTTP.Do(q)
	if e != nil {
		return nil, errors.New("mailbox unavailable or TLS check failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("mailbox HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxWire+1))
	if e != nil || len(b) > maxWire {
		return nil, ErrInvalid
	}
	var reply struct {
		Nonce string
		Items []Item
	}
	if json.Unmarshal(b, &reply) != nil || reply.Nonce != r.Nonce || len(reply.Items) > 128 {
		return nil, ErrInvalid
	}
	return reply.Items, nil
}
func validBody(i Item) bool {
	return len(i.Blob) == 0 && i.Digest == [32]byte{} || len(i.Blob) > 0 && len(i.Blob) <= (8<<20)+128 && sha256.Sum256(i.Blob) == i.Digest
}
