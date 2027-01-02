package chat

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// The owner delegates content moderation only. The digest binds the grant to
// one signed roster, not just its version. Grant snapshots are immutable.
type roomGrant struct {
	Roster    string
	Revision  uint64
	Admins    []string
	Signature []byte
}

func digest(sig []byte) string { return fmt.Sprintf("%x", sha256.Sum256(sig)) }
func (g roomGrant) bytes() []byte {
	g.Signature = nil
	return append([]byte("ChatCli/room-admin/1\x00"), encoded(g)...)
}
func (g roomGrant) valid(l roster) bool {
	if g.Revision == 0 || g.Roster != digest(l.Signature) || len(g.Admins) >= len(l.Members) {
		return false
	}
	for i, id := range g.Admins {
		if id == l.Owner || !l.allows(id, l.Version) || i > 0 && g.Admins[i-1] >= id {
			return false
		}
	}
	return verifyRoom(l.Owner, g.bytes(), g.Signature)
}

// Called under r.mu. No membership decision ever consults this proof.
func (r *Room) moderator(id string) string {
	if id == r.meta.List.Owner {
		return "owner"
	}
	if g := r.meta.Grant; g != nil && slices.Contains(g.Admins, id) {
		return digest(g.Signature)
	}
	return ""
}

func (r *Room) saveMeta(meta roomMeta) error {
	b := encoded(meta)
	defer clear(b)
	if err := r.store.SaveMeta(b); err != nil {
		return err
	}
	r.meta = meta
	return nil
}

func (r *Room) acceptGrant(g *roomGrant) error {
	if g == nil {
		return nil
	}
	if old := r.meta.Grant; old != nil && g.Revision <= old.Revision {
		return nil
	}
	if !g.valid(r.meta.List) {
		return denied
	}
	meta := r.meta
	meta.Grant = g
	if err := r.saveMeta(meta); err != nil {
		return err
	}
	r.window = nil
	return nil
}

func (r *Room) SetAdmin(id string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := r.meta.List
	if r.ctx.Err() != nil || r.damaged || l.Owner != r.self || id == r.self || !l.allows(id, l.Version) {
		return denied
	}
	g := &roomGrant{Roster: digest(l.Signature), Revision: 1}
	if prior := r.meta.Grant; prior != nil {
		g.Revision = prior.Revision + 1
		g.Admins = slices.Clone(prior.Admins)
	}
	i, found := slices.BinarySearch(g.Admins, id)
	if found == on {
		return nil
	}
	if on {
		g.Admins = slices.Insert(g.Admins, i, id)
	} else {
		g.Admins = slices.Delete(g.Admins, i, i+1)
	}
	sig, err := r.key.Sign(g.bytes())
	if err != nil {
		return err
	}
	g.Signature = sig
	return r.acceptGrant(g)
}

// MemberEvent is a local observation. Missing roster versions cannot be
// reconstructed and the timestamp is not evidence of a remote join time.
type MemberEvent struct {
	ID      string
	Version uint64
	At      int64
	Joined  bool
}

func (meta *roomMeta) updateRoster(next roster) {
	prior := meta.List
	meta.List = next
	if next.Version == prior.Version {
		return
	}
	meta.Grant = nil
	meta.Aliases = maps.Clone(meta.Aliases)
	events := slices.Clone(meta.Events)
	now := time.Now().UnixMilli()
	for id, m := range prior.Members {
		if m.Since != next.Members[id].Since {
			delete(meta.Aliases, id)
			events = append(events, MemberEvent{id, next.Version, now, false})
		}
	}
	for id, m := range next.Members {
		if m.Since != prior.Members[id].Since {
			events = append(events, MemberEvent{id, next.Version, now, true})
		}
	}
	meta.Events = slices.Clone(events[max(0, len(events)-64):])
}

func (r *Room) MembershipEvents() []MemberEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return nil
	}
	return slices.Clone(r.meta.Events)
}

func (r *Room) SetMemberAlias(id, label string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	meta := r.meta
	if r.ctx.Err() != nil || r.damaged || id == r.self || !meta.List.allows(id, meta.List.Version) || label != "" && !textsafe.Printable(label, 48) {
		return denied
	}
	meta.Aliases = maps.Clone(meta.Aliases)
	if label == "" {
		delete(meta.Aliases, id)
	} else {
		if meta.Aliases == nil {
			meta.Aliases = make(map[string]string)
		}
		meta.Aliases[id] = label
	}
	return r.saveMeta(meta)
}

func (meta *roomMeta) validTools() bool {
	if len(meta.Events) > 64 || meta.Grant != nil && !meta.Grant.valid(meta.List) {
		return false
	}
	for id, name := range meta.Aliases {
		if !meta.List.allows(id, meta.List.Version) || !textsafe.Printable(name, 48) {
			return false
		}
	}
	for _, event := range meta.Events {
		if event.Version == 0 || event.Version > meta.List.Version || !validID(event.ID) {
			return false
		}
	}
	return true
}
