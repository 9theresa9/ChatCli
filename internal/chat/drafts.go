package chat

import (
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// Drafts never enter the outgoing queue or linked-device journal. A nil
// replacement reads, an empty string clears. Each room owns its own store.
func (n *Client) Draft(peer string, replacement *string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.vault == nil || !n.known[peer] || n.ctx.Err() != nil {
		return "", ErrHistoryLocked
	}
	return draft(n.vault, peer, replacement)
}

// Self is the immutable identity of this open room slot.
func (r *Room) Self() string { return r.self }

func (r *Room) Draft(self string, replacement *string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.damaged || r.ctx.Err() != nil || self != r.self || self == "" {
		return "", ErrHistoryLocked
	}
	return draft(r.store, "room", replacement)
}

func draft(s *history.Store, key string, text *string) (string, error) {
	key = "draft/" + key
	if text == nil {
		var value string
		err := s.View(func(tx *history.Tx) error { _, err := tx.Get(key, &value); return err })
		return value, err
	}
	if *text != "" && (!textsafe.Printable(*text, network.MaxText) || strings.HasPrefix(strings.TrimSpace(*text), "/")) {
		return "", denied
	}
	return *text, s.Update(func(tx *history.Tx) error {
		if *text == "" {
			return tx.Remove(key)
		}
		return tx.Put(key, *text)
	})
}
