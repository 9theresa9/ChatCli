package chat

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// Like the timestamp, the quote travels in printable Text. Changing the
// signed Post JSON would break verification on older peers. A quote is the
// reply author's statement, never proof of identity or a remote index.
type Quote struct {
	Number  int
	Sender  string
	Snippet string
}

func snippet(text string, limit int) string {
	for i := range text {
		if limit == 0 {
			return strings.Clone(text[:i]) + "…"
		}
		limit--
	}
	return strings.Clone(text)
}

func quote(number int, author, body string) Quote {
	return Quote{Number: number, Sender: Nickname(author), Snippet: snippet(body, 48)}
}

func (q Quote) String() string {
	return fmt.Sprintf("[reply #%d %s %q]", q.Number, q.Sender, q.Snippet)
}

// SplitQuote recognizes only the canonical header. Legacy and malformed
// text stays intact, including literal quotes and backslashes.
func SplitQuote(text string) (Quote, string) {
	rest, ok := strings.CutPrefix(text, "[reply #")
	if !ok {
		return Quote{}, text
	}
	num, rest, _ := strings.Cut(rest, " ")
	sender, rest, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 || !textsafe.Printable(sender, 32) {
		return Quote{}, text
	}
	raw, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return Quote{}, text
	}
	s, err := strconv.Unquote(raw)
	body, ok := strings.CutPrefix(rest[len(raw):], "] ")
	q := Quote{n, sender, s}
	if err != nil || !ok || body == "" || !textsafe.Printable(s, 200) || !strings.HasPrefix(text, q.String()+" ") {
		return Quote{}, text
	}
	return q, body
}

var ErrHistoryLocked = errors.New("Unlock a saved chat or room first. Local tests have no history.")
var ErrReplyNumber = errors.New("Message number unavailable in this conversation. Check /history.")

// Reply binds both the lookup and the send to one snapshot of the recipient.
func (n *Client) Reply(number int, body string) (string, error) {
	if n == nil || n.vault == nil || n.ctx.Err() != nil {
		return "", ErrHistoryLocked
	}
	id := n.Focus()
	if id == "" || number < 1 {
		return "", ErrReplyNumber
	}
	if strings.TrimSpace(body) == "" || !textsafe.Printable(body, network.MaxText) {
		return "", errors.New("Invalid reply text.")
	}
	rows, err := n.directHistory(id, number, 1)
	if err != nil {
		return "", errors.New("Cannot read private history. Check storage.")
	}
	if len(rows) != 1 || rows[0].Number != number || rows[0].Recalled {
		return "", ErrReplyNumber
	}
	author := id
	if rows[0].Sent {
		author = n.Self()
	}
	original := rows[0].Text
	if !rows[0].Edited {
		_, original = SplitQuote(original)
	}
	text := quote(number, author, original).String() + " " + body
	if problem := n.SendTo(id, text); problem != "" {
		return "", errors.New(problem)
	}
	return text, nil
}

func (r *Room) Reply(number int, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || r.damaged {
		return ErrHistoryLocked
	}
	if number < 1 || number > r.store.Count() {
		return ErrReplyNumber
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("Invalid reply text.")
	}
	p, err := r.read(number - 1)
	if err != nil {
		return r.corrupt()
	}
	// A new signed post would otherwise reveal pre-admission history.
	for _, m := range r.meta.List.Members {
		if m.Since > p.Version {
			return errors.New("Cannot quote a post from before a current member joined.")
		}
	}
	_, text := splitStamp(p.Text)
	if err := r.store.View(func(tx *history.Tx) error { return project(tx, "room", roomTarget(p), number, &text, &p.Display) }); err != nil {
		return r.corrupt()
	}
	if p.Deleted || p.Hidden || p.Recalled {
		return ErrReplyNumber
	}
	if !p.Edited {
		_, text = SplitQuote(text)
		_, text = displayBody(text)
	}
	if err := r.sendLocked(quote(number, p.Author, text).String() + " " + body); err != nil {
		return errors.New("Reply not saved. Check message length and storage.")
	}
	return nil
}
