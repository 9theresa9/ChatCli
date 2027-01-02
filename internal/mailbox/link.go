package mailbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/9theresa9/ChatCli/internal/history"
)

// A private round has a 60 KB ceiling. 16 KiB leaves space for a direct
// message or a file chunk after base64 expansion.
const chunk = 16 << 10
const maxWire = 12 << 20

var ErrOffline = errors.New("relay device offline")

type Frame struct {
	Seq    uint64
	Reply  bool
	Route  [32]byte
	Offset int
	Last   bool
	Data   []byte
}

type request struct {
	Op   string
	Item Item
}
type response struct {
	Items responseItems
	Error string
}

// Bound the element count during decoding, before a peer can expand a
// response full of tiny JSON objects into millions of in-memory Items.
type responseItems []Item

func (items *responseItems) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*items = nil
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if token, err := d.Token(); err != nil || token != json.Delim('[') {
		return ErrInvalid
	}
	*items = nil
	for d.More() {
		var i Item
		if len(*items) >= maxItems || d.Decode(&i) != nil {
			return ErrInvalid
		}
		*items = append(*items, i)
	}
	if token, err := d.Token(); err != nil || token != json.Delim(']') {
		return ErrInvalid
	}
	return nil
}

type call struct {
	ctx   context.Context
	route [32]byte
	data  []byte
	done  chan response
}

// The caller owns cancellation. Only the established peer's mail loop
// reads or mutates the partial request, response and sequence counters.
type Link struct {
	closeOnce         sync.Once
	calls             chan *call
	closed            chan struct{}
	seq               uint64
	pending           *call
	send, reply       Frame
	inbound, answer   Frame
	self, peer, other string
}

func NewLink(self, peer string) *Link {
	return &Link{self: self, peer: peer, calls: make(chan *call, 1), closed: make(chan struct{})}
}
func (l *Link) Close() { l.closeOnce.Do(func() { close(l.closed) }) }

func (l *Link) Do(ctx context.Context, other, op string, item Item) ([]Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, e := json.Marshal(request{op, item})
	if e != nil || len(b) > maxWire {
		return nil, ErrInvalid
	}
	c := &call{ctx: ctx, route: RouteTag(l.self, other, l.peer), data: b, done: make(chan response, 1)}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.closed:
		return nil, ErrOffline
	case l.calls <- c:
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.closed:
		return nil, ErrOffline
	case r := <-c.done:
		switch r.Error {
		case "":
			return r.Items, nil
		case "full":
			return nil, ErrFull
		default:
			return nil, ErrInvalid
		}
	}
}

func (f *Frame) next() *Frame {
	p := *f
	n := min(chunk, len(f.Data))
	p.Data = f.Data[:n]
	f.Data = f.Data[n:]
	f.Offset += n
	if len(f.Data) == 0 {
		p.Last = true
		*f = Frame{}
	}
	return &p
}

func (l *Link) Next() *Frame {
	if l.pending != nil && l.pending.ctx.Err() != nil {
		l.pending = nil
		l.send, l.answer = Frame{}, Frame{}
	}
	if len(l.reply.Data) > 0 {
		return l.reply.next()
	}
	if l.pending == nil {
		select {
		case c := <-l.calls:
			if c.ctx.Err() != nil {
				return nil
			}
			l.seq++
			l.pending = c
			l.send = Frame{Seq: l.seq, Route: c.route, Data: c.data}
		default:
			return nil
		}
	}
	if len(l.send.Data) == 0 {
		return nil
	}
	return l.send.next()
}

// Reassembly is bounded to one request and one reply per authenticated
// connection. Unexpected offsets and overlong streams fail the round.
func (l *Link) Receive(vault *history.Store, actor string, p *Frame) error {
	if p == nil {
		return nil
	}
	if p.Seq == 0 || actor != l.peer || p.Route == [32]byte{} || p.Offset < 0 || p.Offset > maxWire-len(p.Data) || len(p.Data) == 0 || len(p.Data) > chunk || !p.Last && len(p.Data) != chunk {
		return ErrInvalid
	}
	part := &l.inbound
	if p.Reply {
		if l.pending == nil || p.Seq != l.seq {
			return nil
		} // late reply to a cancelled request
		if p.Route != l.pending.route || len(l.send.Data) > 0 {
			return ErrInvalid
		}
		part = &l.answer
	}
	if p.Offset == 0 {
		*part = Frame{Seq: p.Seq, Route: p.Route}
		if !p.Reply {
			// A new request supersedes a cancelled call with a partial reply.
			l.reply = Frame{}
			// Refuse unauthorized uploads before allocating their buffers.
			var err error
			l.other, err = resolve(vault, actor, l.self, p.Route)
			if err != nil {
				return err
			}
		}
	}
	if p.Seq != part.Seq || p.Route != part.Route || part.Offset != p.Offset {
		return ErrInvalid
	}
	part.Offset += len(p.Data)
	if !p.Reply && l.other == "" {
		if p.Last {
			*part = Frame{}
			l.respond(p, nil, ErrInvalid)
		}
		return nil
	}
	part.Data = append(part.Data, p.Data...)
	if !p.Last {
		return nil
	}
	data := part.Data
	*part = Frame{}
	if p.Reply {
		var r response
		if json.Unmarshal(data, &r) != nil {
			return ErrInvalid
		}
		l.pending.done <- r
		l.pending = nil
		return nil
	}
	var q request
	if json.Unmarshal(data, &q) != nil {
		return ErrInvalid
	}
	items, e := exchange(vault, actor, l.other, q.Op, q.Item)
	l.respond(p, items, e)
	return nil
}

func (l *Link) respond(p *Frame, items []Item, err error) {
	r := response{Items: items}
	switch err {
	case nil:
	case ErrFull:
		r = response{Error: "full"}
	default:
		r = response{Error: "denied"}
	}
	payload, _ := json.Marshal(r)
	l.reply = Frame{Seq: p.Seq, Route: p.Route, Reply: true, Data: payload}
}
