package chat

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// Tools are ordinary signed posts. Older clients relay and display them.
// Commands only select a position: the transmitted reference is immutable.
const roomToolPrefix = "[ChatCli/room/1 "

type roomTool struct{ kind, proof, body string }

func parseRoomTool(text string) roomTool {
	header, body, ok := strings.Cut(text, "] ")
	if !ok || body == "" || !strings.HasPrefix(header, roomToolPrefix) {
		return roomTool{}
	}
	kind, proof, ok := strings.Cut(header[len(roomToolPrefix):], " ")
	if !ok {
		return roomTool{}
	}
	switch kind {
	case "poll":
		if proof != "public" || pollOptions(body) == nil {
			return roomTool{}
		}
	case "vote", "notice", "pin", "all":
		if proof != "owner" {
			if len(proof) != 64 {
				return roomTool{}
			}
			if _, err := hex.DecodeString(proof); err != nil {
				return roomTool{}
			}
		}
	default:
		return roomTool{}
	}
	return roomTool{kind, proof, body}
}
func (t roomTool) text() string { return roomToolPrefix + t.kind + " " + t.proof + "] " + t.body }

func (r *Room) authorizedTool(p Post, t roomTool) bool {
	return p.Version == r.meta.List.Version && t.proof != "" && t.proof == r.moderator(p.Author)
}

func (r *Room) showTool(p Post, t roomTool) string {
	switch t.kind {
	case "poll":
		return "Poll · " + t.body
	case "vote":
		return "Vote · option " + t.body
	}
	if !r.authorizedTool(p, t) {
		return "[inactive group command]"
	}
	switch t.kind {
	case "all":
		return "@all " + t.body
	case "notice":
		return "Announcement · " + t.body
	case "pin":
		if t.body == "off" {
			return "Message unpinned"
		}
		return "Message pinned · /pinmsg"
	}
	return ""
}

type toolPointer struct {
	Number int
	Seq    uint64
}

func toolKey(kind, author, proof string) string { return "group/" + kind + "/" + author + "/" + proof }

// Store only pointers, including when a ballot arrives ahead of its poll.
// The reader checks current authorization, membership and deletion again.
func indexTool(tx *history.Tx, t roomTool, p Post, number int) error {
	if t.kind != "notice" && t.kind != "pin" && t.kind != "vote" {
		return nil
	}
	key := toolKey(t.kind, p.Author, t.proof)
	var prior toolPointer
	if _, err := tx.Get(key, &prior); err != nil || prior.Seq >= p.Seq {
		return err
	}
	return tx.Put(key, toolPointer{number, p.Seq})
}

func (r *Room) toolAt(num int) (Post, roomTool, error) {
	if num < 1 || num > r.store.Count() {
		return Post{}, roomTool{}, ErrReplyNumber
	}
	p, err := r.read(num - 1)
	if err != nil {
		return Post{}, roomTool{}, r.corrupt()
	}
	_, body := splitStamp(p.Text)
	t := parseRoomTool(body)
	if err = r.displayPost(&p, num); err != nil {
		return Post{}, roomTool{}, r.corrupt()
	}
	if p.Deleted || p.Hidden || p.Recalled || p.Edited {
		t = roomTool{}
	}
	return p, t, nil
}
func (r *Room) latestTool(kind, id, proof string) (Post, roomTool, error) {
	var ptr toolPointer
	if err := r.store.View(func(tx *history.Tx) error { _, e := tx.Get(toolKey(kind, id, proof), &ptr); return e }); err != nil {
		return Post{}, roomTool{}, err
	}
	if ptr.Number == 0 {
		return Post{}, roomTool{}, nil
	}
	p, t, err := r.toolAt(ptr.Number)
	if err != nil {
		return Post{}, roomTool{}, err
	}
	if p.Author != id || p.Seq != ptr.Seq {
		return Post{}, roomTool{}, r.corrupt()
	}
	if t.kind != kind || t.proof != proof {
		return Post{}, roomTool{}, nil
	}
	return p, t, nil
}

var errModerator = errors.New("Only the owner or a current content administrator can do that.")

// PublishBoard accepts announcement, mention and pin operations only.
func (r *Room) PublishBoard(kind, body string, number int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return ErrHistoryLocked
	}
	proof := r.moderator(r.self)
	if proof == "" {
		return errModerator
	}
	switch kind {
	case "notice", "all":
		if !textsafe.Printable(body, 2048) {
			return denied
		}
	case "pin":
		if number == 0 {
			body = "off"
			break
		}
		p, _, err := r.toolAt(number)
		if err != nil {
			return err
		}
		if p.Deleted || p.Hidden || p.Recalled {
			return ErrReplyNumber
		}
		for _, m := range r.meta.List.Members {
			if m.Since > p.Version {
				return errors.New("Cannot pin a message predating a current member.")
			}
		}
		body = fmt.Sprintf("%s %d %s", p.Author, p.Seq, token(p))
	default:
		return denied
	}
	return r.sendLocked(roomTool{kind, proof, body}.text())
}

// Resolve one candidate per current moderator. Wall-clock time orders
// concurrent notices for display only. It never grants authority.
func (r *Room) Board(kind string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return "", ErrHistoryLocked
	}
	if kind != "notice" && kind != "pin" {
		return "", denied
	}
	var best Post
	var current roomTool
	for id := range r.meta.List.Members {
		proof := r.moderator(id)
		if proof == "" {
			continue
		}
		p, t, err := r.latestTool(kind, id, proof)
		if err != nil {
			return "", err
		}
		if r.authorizedTool(p, t) && (best.Author == "" || p.At > best.At || p.At == best.At && p.Author > best.Author) {
			best, current = p, t
		}
	}
	if best.Author == "" || current.body == "off" {
		return "No active item.", nil
	}
	if kind == "notice" {
		return Nickname(best.Author) + " · " + current.body, nil
	}
	f := strings.Fields(current.body)
	if len(f) != 3 || !validID(f[0]) {
		return "", ErrReplyNumber
	}
	seq, err := strconv.ParseUint(f[1], 10, 64)
	if err != nil {
		return "", ErrReplyNumber
	}
	pos, ok, err := r.store.Lookup(f[0], seq)
	if err != nil {
		return "", r.corrupt()
	}
	if !ok {
		return "Pinned message is not available locally.", nil
	}
	p, _, err := r.toolAt(pos + 1)
	if err != nil {
		return "", err
	}
	if p.Deleted || p.Hidden || p.Recalled || token(p) != f[2] {
		return "Pinned message is not available locally.", nil
	}
	return fmt.Sprintf("#%d %s > %s", pos+1, Nickname(p.Author), p.Text), nil
}

func pollOptions(body string) []string {
	parts := strings.Split(body, "|")
	if len(parts) < 3 || len(parts) > 9 {
		return nil
	}
	seen := map[string]bool{}
	for i, s := range parts {
		s = strings.TrimSpace(s)
		if !textsafe.Printable(s, 256) || seen[s] {
			return nil
		}
		parts[i] = s
		if i != 0 {
			seen[s] = true
		}
	}
	return parts
}
func (r *Room) Poll(body string) error {
	if pollOptions(body) == nil {
		return errors.New("Use /poll question | option | option (2-8 distinct options).")
	}
	return r.Send(roomTool{"poll", "public", body}.text())
}

func (r *Room) pollAt(num int) (Post, []string, error) {
	p, t, err := r.toolAt(num)
	if err != nil {
		return Post{}, nil, err
	}
	if t.kind != "poll" || p.Version != r.meta.List.Version {
		return Post{}, nil, errors.New("Choose an active poll from the current roster.")
	}
	return p, pollOptions(t.body), nil
}
func (r *Room) Vote(num, option int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return ErrHistoryLocked
	}
	p, options, err := r.pollAt(num)
	if err != nil {
		return err
	}
	if option < 1 || option >= len(options) {
		return errors.New("Choose an option number from the poll.")
	}
	return r.sendLocked(roomTool{"vote", token(p), strconv.Itoa(option)}.text())
}
func (r *Room) Results(num int) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return "", ErrHistoryLocked
	}
	p, options, err := r.pollAt(num)
	if err != nil {
		return "", err
	}
	counts := make([]int, len(options))
	for id := range r.meta.List.Members {
		v, t, err := r.latestTool("vote", id, token(p))
		if err != nil {
			return "", err
		}
		option, err := strconv.Atoi(t.body)
		if err == nil && v.Version == p.Version && option >= 1 && option < len(options) {
			counts[option]++
		}
	}
	var out strings.Builder
	out.WriteString(options[0])
	for i, option := range options[1:] {
		fmt.Fprintf(&out, "\n%d. %s · %d", i+1, option, counts[i+1])
	}
	return out.String(), nil
}
