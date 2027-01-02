package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type draftStore interface {
	Draft(string, *string) (string, error)
}

type draftState struct {
	store         draftStore
	scope, text   string
	dirty, parked bool
}

// Persist on an existing refresh tick or on exit. A contact change must
// never move the previous editor's input into a new conversation.
func (m *model) flushDraft() {
	d := &m.draft
	if !d.dirty {
		return
	}
	if _, err := d.store.Draft(d.scope, &d.text); err != nil {
		m.overlay = "Draft not saved. Check storage."
		return
	}
	d.dirty = false
}

func (m *model) bindDraft(store draftStore, scope string) {
	if scope == m.draft.scope {
		return
	}
	m.flushDraft()
	if m.console != nil {
		m.manage = messageManager{}
	}
	if m.draft.scope != "" && !m.pathMode {
		m.clearDraft()
	}
	m.draft = draftState{}
	if scope == "" || store == nil {
		return
	}
	m.draft = draftState{store: store, scope: scope}
	value, err := store.Draft(scope, nil)
	if err != nil {
		m.overlay = "Draft unavailable."
		return
	}
	m.draft.text = value
	if len(m.input) == 0 && !m.pathMode && !m.overflow {
		m.insertDraft()
	}
}

func (m *model) insertDraft() {
	if m.draft.text != "" {
		m.insert(m.draft.text)
		m.draft.parked = false
	}
}

func (m *model) draftKey(msg tea.Msg) bool {
	if m.draft.scope == "" || m.pathMode {
		return false
	}
	switch k := msg.(type) {
	case refresh, roomTick:
		m.flushDraft()
	case tea.KeyPressMsg:
		if k.Code == tea.KeyF6 {
			if len(m.input) == 0 {
				m.insertDraft()
			} else if text := strings.TrimSpace(string(m.input)); !m.overflow && text != "" && !strings.HasPrefix(text, "/") {
				m.flushDraft()
				if !m.draft.dirty {
					m.draft.parked = true
					m.clearDraft()
				}
			}
			return true
		}
	}
	return false
}

func (m *model) captureDraft() {
	d := &m.draft
	if d.scope == "" || m.pathMode || m.overflow {
		return
	}
	text := string(m.input)
	if strings.TrimSpace(text) == "" {
		text = ""
	}
	if strings.HasPrefix(strings.TrimSpace(text), "/") || d.parked && text == "" {
		return
	}
	d.parked = false
	if text != d.text {
		d.text, d.dirty = text, true
		if text == "" {
			m.flushDraft()
		}
	}
}
