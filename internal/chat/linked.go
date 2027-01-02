package chat

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// An explicit, bilateral grant is distinct from an ordinary friend or relay.
// The log contains pointers, never another copy of local plaintext.
type syncRef struct {
	Peer    string
	Number  int    `json:",omitempty"`
	Version uint64 `json:",omitempty"`
	Seq     uint64 `json:",omitempty"`
	Digest  string `json:",omitempty"`
	Source  string `json:",omitempty"`
}
type mirrorPage struct {
	Skip                     bool
	Have, Index              uint64
	Ref                      syncRef
	Text, State              string
	Sent, Deleted            bool
	Edited, Recalled, Hidden bool `json:",omitempty"`
	At                       int64
}

func journal(tx *history.Tx, ref syncRef) error {
	var tail uint64
	if _, err := tx.Get("journal", &tail); err != nil {
		return err
	}
	tail++
	if err := tx.Put(fmt.Sprintf("journal/%d", tail), ref); err != nil {
		return err
	}
	return tx.Put("journal", tail)
}
func linked(tx *history.Tx, id string) bool {
	var allow bool
	ok, e := tx.Get("device/"+id, &allow)
	return ok && e == nil && allow
}
func (n *Client) LinkDevice(id string, on bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || !n.known[id] || id == n.Self() {
		return denied
	}
	return n.vault.Update(func(tx *history.Tx) error {
		if !on {
			return tx.Remove("device/" + id)
		}
		var seeded bool
		if _, err := tx.Get("seeded", &seeded); err != nil {
			return err
		}
		if !seeded {
			for peer := range n.known {
				var log directLog
				if _, err := tx.Get("log/"+peer, &log); err != nil {
					return err
				}
				for i := 1; i <= log.Count; i++ {
					if err := journal(tx, syncRef{Peer: peer, Number: i}); err != nil {
						return err
					}
				}
			}
			if err := tx.Put("seeded", true); err != nil {
				return err
			}
		}
		return tx.Put("device/"+id, true)
	})
}
func (r *Room) LinkDevice(id string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || r.self == id || !r.meta.List.allows(id, r.meta.List.Version) {
		return denied
	}
	return r.store.Update(func(tx *history.Tx) error { return tx.Put("device/"+roomLink(id, r.meta.List), on) })
}

// Nothing is sent until the other device advertises its own grant on
// this authenticated connection. Have acknowledges a durable prefix.
func roomLink(id string, list roster) string { return fmt.Sprintf("%s/%d", id, list.Members[id].Since) }
func mirrorOut(tx *history.Tx, id string, peer *mirrorPage, n *Client) (*mirrorPage, error) {
	if !linked(tx, id) {
		return nil, nil
	}
	var m mirrorPage
	if _, e := tx.Get("seen/"+id, &m.Have); e != nil {
		return nil, e
	}
	if peer == nil {
		return &m, nil
	}
	var tail uint64
	if _, e := tx.Get("journal", &tail); e != nil {
		return nil, e
	}
	if peer.Have >= tail {
		return &m, nil
	}
	m.Index = peer.Have + 1
	if ok, e := tx.Get(fmt.Sprintf("journal/%d", m.Index), &m.Ref); e != nil || !ok {
		return nil, history.ErrLocked
	}
	ref := m.Ref
	if ref.Source != "" {
		if ref.Source != id {
			m.Ref = syncRef{}
			m.Skip = true
		}
		return &m, nil
	}
	if n == nil {
		return &m, nil
	}
	row, e := readDirect(tx, ref.Peer, ref.Number)
	if e != nil {
		return nil, e
	}
	if e = n.displayDirect(tx, ref.Peer, &row); e != nil {
		return nil, e
	}
	m.Text, m.At, m.Sent, m.State, m.Deleted = row.Text, row.At, row.Sent, row.State, row.Deleted || row.Hidden
	m.Ref.Digest = row.ID
	m.Edited, m.Recalled, m.Hidden = row.Edited, row.Recalled, row.Hidden
	return &m, nil
}
func acceptMirror(tx *history.Tx, id string, m *mirrorPage, save func() error) error {
	if !linked(tx, id) {
		return nil
	}
	var seen uint64
	key := "seen/" + id
	if _, e := tx.Get(key, &seen); e != nil {
		return e
	}
	if m.Index <= seen {
		return nil
	}
	if m.Index != seen+1 || !m.Skip && !validID(m.Ref.Peer) {
		return denied
	}
	if m.Skip {
		return tx.Put(key, m.Index)
	}
	if e := save(); e != nil {
		return e
	}
	return tx.Put(key, m.Index)
}

func mirrorKey(origin string, ref syncRef) string {
	return fmt.Sprintf("mirror/%s/%s/%d", origin, ref.Peer, ref.Number)
}
func (n *Client) acceptCopy(id string, m *mirrorPage) error {
	if m == nil || m.Index == 0 {
		return nil
	}
	removed := false
	err := n.vault.Update(func(tx *history.Tx) error {
		return acceptMirror(tx, id, m, func() error {
			ref := m.Ref
			if ref.Number < 1 || len(ref.Digest) != 32 {
				return denied
			}
			if _, e := hex.DecodeString(ref.Digest); e != nil {
				return denied
			}
			if ref.Source != "" {
				if ref.Source != n.Self() {
					return denied
				}
				row, e := readDirect(tx, ref.Peer, ref.Number)
				if e != nil || row.ID != ref.Digest {
					return denied
				}
				removed = !row.Deleted
				return n.erasePrivate(tx, ref.Peer, ref.Number)
			}
			if m.At < 0 || m.At >= 253402300800000 || m.Hidden && !m.Deleted || !m.Deleted && !textsafe.Printable(m.Text, 4096) || m.State != "" && !textsafe.Printable(m.State, 20) {
				return denied
			}
			key := mirrorKey(id, ref)
			var num int
			ok, e := tx.Get(key, &num)
			if e != nil {
				return e
			}
			if !ok {
				if _, e = tx.Get("copies", &num); e != nil {
					return e
				}
				num++
				if e = tx.Put("copies", num); e != nil {
					return e
				}
				if e = tx.Put(key, num); e != nil {
					return e
				}
			}
			k := fmt.Sprintf("copy/%d", num)
			var old copyRow
			if _, e = tx.Get(k, &old); e != nil {
				return e
			}
			if old.Origin != "" && (old.Origin != id || old.Page.Ref.Digest != ref.Digest) {
				return denied
			}
			if old.Page.Deleted {
				// Never restore a local tombstone. Only a matching tombstone
				// from this source confirms the queued deletion.
				if old.Removing && m.Deleted {
					old.Removing = false
					return tx.Put(k, old)
				}
				return nil
			}
			page := *m
			if page.Deleted {
				page.Text = ""
			} else if page.Recalled {
				page.Text = recalled
			}
			return tx.Put(k, copyRow{Origin: id, Page: page})
		})
	})
	if err == nil && removed {
		n.revision.Add(1)
	}
	return err
}

type copyRow struct {
	Origin   string
	Page     mirrorPage
	Removing bool `json:",omitempty"`
}

func (n *Client) Copies(end int, remove bool) (string, error) {
	if n.vault == nil || end < 0 || remove && end == 0 {
		return "", denied
	}
	var lines []string
	run := n.vault.View
	if remove {
		run = n.vault.Update
	}
	err := run(func(tx *history.Tx) error {
		var total int
		if _, e := tx.Get("copies", &total); e != nil {
			return e
		}
		if end > total {
			return ErrReplyNumber
		}
		first := max(1, end-19)
		if end == 0 {
			end = total
			first = max(1, end-19)
		}
		if remove {
			first = end
		}
		for i := first; i <= end; i++ {
			var row copyRow
			key := fmt.Sprintf("copy/%d", i)
			if ok, e := tx.Get(key, &row); e != nil || !ok {
				return ErrReplyNumber
			}
			m := row.Page
			if m.Deleted {
				continue
			}
			if remove {
				ref := syncRef{Source: row.Origin, Peer: m.Ref.Peer, Number: m.Ref.Number, Digest: m.Ref.Digest}
				if e := journal(tx, ref); e != nil {
					return e
				}
				row.Page.Text = ""
				row.Page.Deleted = true
				row.Removing = true
				if e := tx.Put(key, row); e != nil {
					return e
				}
				continue
			}
			side := "from"
			if m.Sent {
				side = "to"
			}
			lines = append(lines, fmt.Sprintf("#%d [%s] %s %s %s %s", i, Nickname(row.Origin), side, Nickname(m.Ref.Peer), m.Text, m.State))
		}
		return nil
	})
	if remove && err == nil {
		return "Linked copy deletion queued.", nil
	}
	if len(lines) == 0 {
		return "No linked copies.", err
	}
	return strings.Join(lines, "\n"), err
}

func recordCopy(tx *history.Tx, id string, num int) error {
	var enabled bool
	if _, e := tx.Get("seeded", &enabled); e != nil || !enabled {
		return e
	}
	return journal(tx, syncRef{Peer: id, Number: num})
}
func (r *Room) acceptRemoval(id string, m *mirrorPage) error {
	if m == nil || m.Index == 0 {
		return nil
	}
	grant := roomLink(id, r.meta.List)
	var allowed bool
	if e := r.store.View(func(tx *history.Tx) error { allowed = linked(tx, grant); return nil }); e != nil || !allowed {
		return e
	}
	if m.Skip {
		return r.store.Update(func(tx *history.Tx) error { return acceptMirror(tx, grant, m, nil) })
	}
	ref := m.Ref
	if _, err := hex.DecodeString(ref.Digest); err != nil {
		return denied
	}
	if ref.Source != "" || !validID(ref.Peer) || !r.meta.List.allows(id, ref.Version) || !r.meta.List.allows(r.self, ref.Version) || len(ref.Digest) != 64 || ref.Seq == 0 {
		return denied
	}
	pos, ok, e := r.store.Lookup(ref.Peer, ref.Seq)
	if e != nil {
		return e
	}
	var p Post
	if ok {
		p, e = r.read(pos)
		if e != nil || p.Version != ref.Version || token(p) != ref.Digest {
			return denied
		}
	}
	return r.store.Update(func(tx *history.Tx) error {
		return acceptMirror(tx, grant, m, func() error {
			if ok && !p.Deleted {
				r.window = nil
				p.Text = ""
				if e := tx.ReplaceMessage(pos+1, encoded(p)); e != nil {
					return e
				}
				if e := journal(tx, ref); e != nil {
					return e
				}
			}
			if !ok {
				key := changeKey("room", ref.Peer+"/"+ref.Digest)
				var state changes
				if _, err := tx.Get(key, &state); err != nil || state.Deleted {
					return err
				}
				if err := journal(tx, ref); err != nil {
					return err
				}
				return tx.Put(key, changes{Deleted: true})
			}
			return erase(tx, "room", ref.Peer+"/"+ref.Digest, pos+1)
		})
	})
}
