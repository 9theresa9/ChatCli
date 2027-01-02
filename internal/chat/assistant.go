package chat

import (
	"github.com/9theresa9/ChatCli/internal/ai"
	"github.com/9theresa9/ChatCli/internal/history"
)

const assistantKey = "settings/assistant"

// AssistantConfig reads when next is nil. An empty value resets this vault
// to the startup environment. No keys or URLs belong to this preference.
func (n *Client) AssistantConfig(next *ai.Config) (ai.Config, error) {
	if n.vault == nil || n.ctx.Err() != nil {
		return ai.Config{}, ErrHistoryLocked
	}
	return assistantConfig(n.vault, next)
}

func (r *Room) AssistantConfig(next *ai.Config) (ai.Config, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.damaged || r.ctx.Err() != nil {
		return ai.Config{}, ErrHistoryLocked
	}
	return assistantConfig(r.store, next)
}

func assistantConfig(store *history.Store, next *ai.Config) (ai.Config, error) {
	var cfg ai.Config
	if next == nil {
		err := store.View(func(tx *history.Tx) error {
			_, err := tx.Get(assistantKey, &cfg)
			return err
		})
		return cfg, err
	}
	cfg = *next
	if !cfg.Valid() {
		return ai.Config{}, ai.ErrRequest
	}
	err := store.Update(func(tx *history.Tx) error {
		if cfg == (ai.Config{}) {
			return tx.Remove(assistantKey)
		}
		return tx.Put(assistantKey, cfg)
	})
	return cfg, err
}

// UnreadEntries never marks a message read and never follows mutable focus.
func (n *Client) UnreadEntries(scope string, end int) ([]Entry, error) {
	rows, err := n.directHistory(scope, end, 100)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, row := range rows {
		if !row.Sent && !row.Recalled && row.State != "Read" {
			entries = append(entries, Entry{Number: row.Number, Text: row.Text})
		}
	}
	return entries, nil
}

func (r *Room) UnreadEntries(scope string, end int) ([]Entry, error) {
	if scope != r.self {
		return nil, ErrHistoryLocked
	}
	rows, err := r.Entries(end)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	err = r.store.View(func(tx *history.Tx) error {
		for _, row := range rows {
			if row.Recalled {
				continue
			}
			var post unreadPost
			found, err := tx.Get(unreadKey+"/"+row.Target, &post)
			if err != nil {
				return err
			}
			if found && post.Number == row.Number {
				entries = append(entries, row)
			}
		}
		return nil
	})
	return entries, err
}
