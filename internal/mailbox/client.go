package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/libp2p/go-libp2p/core/crypto"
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

// HTTPClient must honor the request context and enforce HTTPS without redirects.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

type Remote struct {
	Origin, Self, Peer string
	Sign               crypto.PrivKey
	HTTP               HTTPClient
}

func (c Remote) Do(ctx context.Context, op string, item Item) ([]Item, error) {
	if !Endpoint(c.Origin) {
		return nil, ErrEndpoint
	}
	if c.HTTP == nil || c.Sign == nil {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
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
		return nil, transportError(ctx, e)
	}
	if res == nil || res.Body == nil {
		return nil, ErrInvalid
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, HTTPError(res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxWire+1))
	if e != nil {
		return nil, transportError(ctx, e)
	}
	if len(b) > maxWire {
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
