// Package mailbox stores opaque, expiring envelopes on a mutually trusted
// LAN peer. The direct Noise session fixes the actor for every request.
package mailbox

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

type pair [2]string
type entry struct {
	Item Item
	Size int
}

const pairKey = "relay/pairs"
const maxItems = 128
const maxBytes = 32 << 20

var ErrFull = errors.New("local relay quota exceeded")

func route(a, b string) pair {
	if a > b {
		a, b = b, a
	}
	return pair{a, b}
}

// RouteTag lets a helper match only its existing pair grants. Initial
// probes need not disclose an unknown third device's full ID. It is not
// an authorization token: transactions still check the authenticated actor.
func RouteTag(a, b, helper string) [32]byte {
	p := route(a, b)
	return sha256.Sum256([]byte("ChatCli/relay/1/" + p[0] + "/" + p[1] + "/" + helper))
}

func resolve(vault *history.Store, actor, helper string, tag [32]byte) (string, error) {
	var other string
	err := vault.View(func(tx *history.Tx) error {
		var pairs []pair
		if _, err := tx.Get(pairKey, &pairs); err != nil {
			return err
		}
		for _, p := range pairs {
			if (p[0] == actor || p[1] == actor) && tag == RouteTag(p[0], p[1], helper) {
				other = p[0]
				if other == actor {
					other = p[1]
				}
				break
			}
		}
		return nil
	})
	return other, err
}

func prefix(from, to string) string { return "relay/spool/" + from + "/" + to + "/" }

func allowed(tx *history.Tx, a, b string) bool {
	var pairs []pair
	_, e := tx.Get(pairKey, &pairs)
	return e == nil && slices.Contains(pairs, route(a, b))
}

// Permit changes one bilateral route. Removing trust also discards both
// encrypted queues rather than exposing them after future re-pairing.
func Permit(tx *history.Tx, a, b string, allow bool) error {
	if a == b {
		return ErrInvalid
	}
	for _, id := range []string{a, b} {
		if _, err := deviceKey(id); err != nil {
			return err
		}
	}
	var pairs []pair
	if _, e := tx.Get(pairKey, &pairs); e != nil {
		return e
	}
	p := route(a, b)
	i := slices.Index(pairs, p)
	if allow {
		if i >= 0 {
			return nil
		}
		if len(pairs) >= 45 {
			return ErrFull
		}
		return tx.Put(pairKey, append(pairs, p))
	}
	if i < 0 {
		return nil
	}
	for _, key := range []string{prefix(a, b), prefix(b, a)} {
		if _, e := prune(tx, key, 0); e != nil {
			return e
		}
	}
	return tx.Put(pairKey, slices.Delete(pairs, i, i+1))
}

func Forget(tx *history.Tx, id string) error {
	var pairs []pair
	if _, e := tx.Get(pairKey, &pairs); e != nil {
		return e
	}
	for _, p := range pairs {
		if p[0] == id || p[1] == id {
			if e := Permit(tx, p[0], p[1], false); e != nil {
				return e
			}
		}
	}
	return nil
}

// Only scan metadata. File bodies occupy separate encrypted records.
func prune(tx *history.Tx, key string, now int64) ([]entry, error) {
	var rows []entry
	if _, e := tx.Get(key, &rows); e != nil {
		return nil, e
	}
	keep := rows[:0]
	for _, r := range rows {
		if now != 0 && r.Item.Expiry > now {
			keep = append(keep, r)
		} else if e := tx.Remove(key + r.Item.ID); e != nil {
			return nil, e
		}
	}
	if len(keep) != len(rows) {
		if e := tx.Put(key, keep); e != nil {
			return nil, e
		}
	}
	return keep, nil
}
func Sweep(vault *history.Store) error {
	var pairs []pair
	if err := vault.View(func(tx *history.Tx) error { _, e := tx.Get(pairKey, &pairs); return e }); err != nil || len(pairs) == 0 {
		return err
	}
	return vault.Update(func(tx *history.Tx) error {
		now := time.Now().Unix()
		for _, p := range pairs {
			for _, key := range []string{prefix(p[0], p[1]), prefix(p[1], p[0])} {
				if _, e := prune(tx, key, now); e != nil {
					return e
				}
			}
		}
		return nil
	})
}

// Usage is local to the helper and reports only live per-direction totals.
func Usage(vault *history.Store, a, b string) ([2]string, error) {
	var out [2]string
	err := vault.View(func(tx *history.Tx) error {
		if !allowed(tx, a, b) {
			return ErrInvalid
		}
		now := time.Now().Unix()
		for i, key := range []string{prefix(a, b), prefix(b, a)} {
			var rows []entry
			if _, err := tx.Get(key, &rows); err != nil {
				return err
			}
			count, size := 0, 0
			for _, r := range rows {
				if r.Item.Expiry > now {
					count++
					size += r.Size
				}
			}
			out[i] = fmt.Sprintf("%d/%d items, %d/%d bytes", count, maxItems, size, maxBytes)
		}
		return nil
	})
	return out, err
}

// The authenticated requester can put and withdraw only as itself, and
// can list, get or drop only envelopes addressed to itself.
func exchange(vault *history.Store, actor, other, op string, item Item) ([]Item, error) {
	from, to := other, actor
	if op == "put" || op == "withdraw" {
		from, to = actor, other
	}
	key := prefix(from, to)
	if op != "list" {
		if _, e := hex.DecodeString(item.ID); e != nil || len(item.ID) != 64 {
			return nil, ErrInvalid
		}
	}
	if op == "put" {
		if len(item.Blob) > (8<<20)+128 || !item.Verify(from, to) {
			return nil, ErrInvalid
		}
		var digest [32]byte
		if len(item.Blob) > 0 {
			digest = sha256.Sum256(item.Blob)
		}
		if digest != item.Digest {
			return nil, ErrInvalid
		}
	}
	var result []Item
	run := vault.View
	if op == "drop" || op == "put" || op == "withdraw" {
		run = vault.Update
	}
	err := run(func(tx *history.Tx) error {
		if !allowed(tx, actor, other) {
			return ErrInvalid
		}
		var rows []entry
		now := time.Now().Unix()
		if op == "put" {
			var e error
			rows, e = prune(tx, key, now)
			if e != nil {
				return e
			}
		} else if _, e := tx.Get(key, &rows); e != nil {
			return e
		}
		total := 0
		for i, r := range rows {
			if r.Item.Expiry <= now {
				continue
			}
			total += r.Size
			if op == "list" {
				result = append(result, r.Item)
				continue
			}
			if r.Item.ID != item.ID {
				continue
			}
			switch op {
			case "drop", "withdraw":
				if e := tx.Remove(key + item.ID); e != nil {
					return e
				}
				return tx.Put(key, slices.Delete(rows, i, i+1))
			case "get":
				if ok, e := tx.Get(key+item.ID, &r.Item.Blob); !ok || e != nil {
					return ErrInvalid
				}
			case "put":
			default:
				return ErrInvalid
			}
			result = []Item{r.Item}
			return nil
		}
		switch op {
		case "drop", "withdraw", "list":
			return nil
		case "put":
			size := len(item.Blob) + len(item.Header)
			if len(rows) >= maxItems || total+size > maxBytes {
				return ErrFull
			}
			if len(item.Blob) > 0 {
				if e := tx.Put(key+item.ID, item.Blob); e != nil {
					return e
				}
			}
			item.Blob = nil
			result = []Item{item}
			return tx.Put(key, append(rows, entry{item, size}))
		default:
			return ErrInvalid
		}
	})
	return result, err
}
