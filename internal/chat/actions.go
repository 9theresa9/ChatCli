package chat

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// Changes travel in the authenticated message stream, so an offline edit
// has the same ordering, retry and replay rules as an ordinary message.
// Targets use immutable sender IDs and message IDs, never display numbers.
type change struct {
	kind, target, body string
	revision           uint64
}

const changePrefix = "[ChatCli/1 "
const recalled = "[recalled]"

func parseChange(text string) change {
	header, body, ok := strings.Cut(text, "] ")
	if !ok || !strings.HasPrefix(header, changePrefix) {
		return change{}
	}
	f := strings.Fields(header[len(changePrefix):])
	if len(f) != 3 {
		return change{}
	}
	switch f[0] {
	case "edit", "thread":
		if body == "" {
			return change{}
		}
	case "recall":
		if body != recalled {
			return change{}
		}
	case "react":
		if !textsafe.Printable(body, 24) {
			return change{}
		}
	default:
		return change{}
	}
	rev, err := strconv.ParseUint(f[2], 10, 64)
	if err != nil || rev == 0 {
		return change{}
	}
	author, key, ok := strings.Cut(f[1], "/")
	if !ok || !validID(author) || (len(key) != 32 && len(key) != 64) {
		return change{}
	}
	if _, err := hex.DecodeString(key); err != nil {
		return change{}
	}
	return change{f[0], f[1], body, rev}
}

func (c change) hidden() bool   { return c.kind != "" && c.kind != "thread" }
func (c change) author() string { a, _, _ := strings.Cut(c.target, "/"); return a }

type reaction struct {
	Revision uint64
	Text     string
}
type changes struct {
	Revision          uint64
	Edit              string
	Recalled, Deleted bool
	Reactions         map[string]reaction
}

func changeKey(scope, target string) string { return "changes/" + scope + "/" + target }
func (s changes) next(kind, target, actor, body string) (string, error) {
	if s.Recalled || s.Deleted {
		return "", ErrReplyNumber
	}
	rev := s.Revision
	if kind == "react" {
		rev = s.Reactions[actor].Revision
	}
	if kind == "edit" || kind == "recall" {
		if !strings.HasPrefix(target, actor+"/") {
			return "", errors.New("Only the author can edit or recall a message.")
		}
	}
	if kind == "recall" {
		body = recalled
	}
	text := fmt.Sprintf("%s%s %s %d] %s", changePrefix, kind, target, rev+1, body)
	if parseChange(text).kind != kind || kind == "" {
		return "", errors.New("Invalid message action or text.")
	}
	return text, nil
}

func applyChange(tx *history.Tx, scope, actor string, c change, number int) error {
	if err := appendAction(tx, scope, number, c); err != nil {
		return err
	}
	if !c.hidden() {
		return nil
	}
	key := changeKey(scope, c.target)
	var s changes
	if _, err := tx.Get(key, &s); err != nil {
		return err
	}
	if s.Deleted || s.Recalled {
		return nil
	}
	if c.kind == "react" {
		if s.Reactions == nil {
			s.Reactions = make(map[string]reaction)
		}
		if c.revision <= s.Reactions[actor].Revision {
			return nil
		}
		s.Reactions[actor] = reaction{c.revision, c.body}
	} else {
		if actor != c.author() || c.revision <= s.Revision {
			return nil
		}
		s.Revision = c.revision
		if c.kind == "recall" {
			if scope == "room" {
				if err := dropUnread(tx, c.target); err != nil {
					return err
				}
			}
			s.Recalled = true
			s.Edit = ""
			s.Reactions = nil
		} else {
			s.Edit = c.body
		}
	}
	return tx.Put(key, s)
}

type Display struct {
	Hidden, Deleted, Recalled, Edited, Starred bool
	Reactions, Thread                          string
}

func project(tx *history.Tx, scope, target string, number int, text *string, d *Display) error {
	c := parseChange(*text)
	if c.hidden() {
		d.Hidden = true
		*text = ""
		return nil
	}
	if c.kind == "thread" {
		d.Thread = c.target
		*text = c.body
	}
	var s changes
	if _, err := tx.Get(changeKey(scope, target), &s); err != nil {
		return err
	}
	if s.Deleted {
		d.Deleted = true
		*text = ""
		return nil
	}
	if s.Recalled {
		d.Recalled = true
		*text = recalled
		return nil
	}
	if s.Edit != "" {
		*text = s.Edit
		d.Edited = true
	}
	if _, err := tx.Get(fmt.Sprintf("star/%s/%d", scope, number), &d.Starred); err != nil {
		return err
	}
	var reactions []string
	for _, v := range s.Reactions {
		if v.Text != "-" {
			reactions = append(reactions, v.Text)
		}
	}
	slices.Sort(reactions)
	d.Reactions = strings.Join(reactions, " ")
	return nil
}
func (d Display) Label() string {
	var labels []string
	if d.Starred {
		labels = append(labels, "★")
	}
	if d.Thread != "" {
		labels = append(labels, "↳")
	}
	if d.Edited {
		labels = append(labels, "edited")
	}
	if d.Reactions != "" {
		labels = append(labels, d.Reactions)
	}
	return strings.Join(labels, " ")
}
func directTarget(row DirectRow, peer, self string) string {
	if row.Sent {
		return self + "/" + row.ID
	}
	return peer + "/" + row.ID
}
func (n *Client) displayDirect(tx *history.Tx, id string, row *DirectRow) error {
	if row.Deleted {
		return nil
	}
	return project(tx, id, directTarget(*row, id, n.Self()), row.Number, &row.Text, &row.Display)
}
func roomTarget(p Post) string { return p.Author + "/" + token(p) }
func (r *Room) displayPost(p *Post, number int) error {
	if p.Deleted {
		return nil
	}
	p.At, p.Text = splitStamp(p.Text)
	tool := parseRoomTool(p.Text)
	original := p.Text
	if c := parseChange(original); c.kind == "thread" {
		original = c.body
	}
	if err := r.store.View(func(tx *history.Tx) error {
		return project(tx, "room", roomTarget(*p), number, &p.Text, &p.Display)
	}); err != nil {
		return err
	}
	if tool.kind != "" && !p.Edited && !p.Recalled && !p.Deleted {
		p.Text = r.showTool(*p, tool)
		return nil
	}
	if p.Edited {
		name, _ := displayPost(original)
		p.Text = RoomText(name, p.Text)
	}
	p.Name, p.Text = displayPost(p.Text)
	return nil
}

func actionText(store *history.Store, scope, target, actor, kind, body string) (string, error) {
	var s changes
	if err := store.View(func(tx *history.Tx) error { _, err := tx.Get(changeKey(scope, target), &s); return err }); err != nil {
		return "", err
	}
	return s.next(kind, target, actor, body)
}
func (n *Client) Change(kind string, num int, body string) error {
	id := n.Focus()
	rows, e := n.directHistory(id, num, 1)
	if e != nil {
		return e
	}
	if len(rows) != 1 || num < 1 || rows[0].Number != num || rows[0].At == 0 {
		return ErrReplyNumber
	}
	text, e := actionText(n.vault, id, directTarget(rows[0], id, n.Self()), n.Self(), kind, body)
	if e != nil {
		return e
	}
	if msg := n.sendText(id, text); msg != "" {
		return errors.New(msg)
	}
	return nil
}
func (r *Room) Change(kind string, num int, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged || num < 1 || num > r.store.Count() {
		return ErrReplyNumber
	}
	p, e := r.read(num - 1)
	if e != nil {
		return r.corrupt()
	}
	if p.Deleted {
		return ErrReplyNumber
	}
	_, raw := splitStamp(p.Text)
	if kind == "edit" && parseRoomTool(raw).kind != "" {
		return errors.New("Recall the group command and post a replacement.")
	}
	if parseChange(raw).hidden() {
		return ErrReplyNumber
	}
	for _, m := range r.meta.List.Members {
		if m.Since > p.Version && kind != "recall" {
			return errors.New("Cannot reference a post predating a current member.")
		}
	}
	text, e := actionText(r.store, "room", roomTarget(p), r.self, kind, body)
	if e != nil {
		return e
	}
	return r.sendLocked(text)
}
