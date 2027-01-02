// Package mailbox handles opaque, expiring private deliveries. Authorization
// and local archive transactions are owned by the chat session.
package mailbox

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/crypto/nacl/box"
)

const Lifetime = 7 * 24 * time.Hour

var ErrInvalid = errors.New("invalid mailbox signature, key or envelope")

type Keys struct{ Public, Secret, Remote [32]byte }

func Generate() (Keys, error) {
	pub, priv, e := box.GenerateKey(rand.Reader)
	if e != nil {
		return Keys{}, e
	}
	return Keys{Public: *pub, Secret: *priv}, nil
}
func verify(id string, data, sig []byte) bool {
	key, e := deviceKey(id)
	if e != nil || len(sig) != 64 {
		return false
	}
	ok, e := key.Verify(data, sig)
	return e == nil && ok
}

func deviceKey(id string) (crypto.PubKey, error) {
	if len(id) != 52 {
		return nil, ErrInvalid
	}
	p, e := peer.Decode(id)
	if e != nil || p.String() != id {
		return nil, ErrInvalid
	}
	key, e := p.ExtractPublicKey()
	if e != nil || key.Type() != crypto.Ed25519 {
		return nil, ErrInvalid
	}
	return key, nil
}

type Item struct {
	ID        string
	Expiry    int64
	Header    []byte
	Digest    [32]byte
	Signature []byte
	Blob      []byte `json:",omitempty"`
}

func (i Item) signed(from, to string) []byte {
	i.Blob = nil
	i.Signature = nil
	raw, _ := json.Marshal(i)
	return append([]byte("ChatCli/mailbox/1/item/"+from+"/"+to+"/"), raw...)
}
func (i Item) valid(from, to string, now int64) bool {
	return i.Expiry > now && i.Expiry <= now+int64(Lifetime/time.Second)+60 && len(i.Header) <= 32768 && verify(from, i.signed(from, to), i.Signature)
}
func (k Keys) Seal(signer crypto.PrivKey, from, to, id string, header, body []byte) (Item, error) {
	return k.SealUntil(signer, from, to, id, header, body, time.Now().Add(Lifetime).Unix())
}

// SealUntil allows a delayed second copy without extending retention.
func (k Keys) SealUntil(signer crypto.PrivKey, from, to, id string, header, body []byte, expiry int64) (Item, error) {
	now := time.Now().Unix()
	if expiry <= now || expiry > now+int64(Lifetime/time.Second) {
		return Item{}, ErrInvalid
	}
	i := Item{ID: id, Expiry: expiry}
	if k.Remote == [32]byte{} {
		return Item{}, ErrInvalid
	}
	var e error
	i.Header, e = box.SealAnonymous(nil, header, &k.Remote, rand.Reader)
	if e != nil {
		return Item{}, e
	}
	if len(body) > 0 {
		i.Blob, e = box.SealAnonymous(nil, body, &k.Remote, rand.Reader)
		if e != nil {
			return Item{}, e
		}
		i.Digest = sha256.Sum256(i.Blob)
	}
	i.Signature, e = signer.Sign(i.signed(from, to))
	return i, e
}
func (k Keys) Open(i Item, from, to string) ([]byte, error) {
	if !i.valid(from, to, time.Now().Unix()) {
		return nil, ErrInvalid
	}
	b, ok := box.OpenAnonymous(nil, i.Header, &k.Public, &k.Secret)
	if !ok {
		return nil, ErrInvalid
	}
	return b, nil
}

// Only called after verifying the signed header and accepting the offer.
func (k Keys) OpenFile(i Item, blob []byte) ([]byte, error) {
	if sha256.Sum256(blob) != i.Digest {
		return nil, ErrInvalid
	}
	data, ok := box.OpenAnonymous(nil, blob, &k.Public, &k.Secret)
	if !ok {
		return nil, ErrInvalid
	}
	return data, nil
}

func (i Item) Verify(from, to string) bool { return i.valid(from, to, time.Now().Unix()) }
