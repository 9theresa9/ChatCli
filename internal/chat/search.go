package chat

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/textsafe"
)

// Each explicit page bounds the disk reads and signature checks per log.
// A Search belongs to one UI command. Only short matching excerpts survive.
const searchWindow = 256
const searchLimit = 8

type Search struct {
	Scope            string
	Page             int
	Hits             []SearchHit
	Older, Truncated bool
	keyword, from    string
	after, before    time.Time
	ends             map[string]int
	continuing       bool
	cursor           searchKey
}

type SearchHit struct {
	Conversation, Sender, Text string
	Number                     int
	At                         int64
	source                     string
}

// Equal timestamps are common. Compare the full source identity rather than
// its display suffix, then the stable local position, independent of scan order.
type searchKey struct {
	at     int64
	source string
	number int
}

func (h SearchHit) key() searchKey { return searchKey{h.At, h.source, h.Number} }
func (a searchKey) precedes(b searchKey) bool {
	if a.at != b.at {
		return a.at > b.at
	}
	if a.source != b.source {
		return a.source < b.source
	}
	return a.number > b.number
}

// Next keeps the filters and high-water marks, never the previous snippets.
// Finish the current window before moving to older records in every log.
func (q *Search) Next() *Search {
	if !q.Truncated && !q.Older {
		return nil
	}
	next := *q
	next.Hits = nil
	next.Older, next.Truncated = false, false
	next.continuing = true
	if q.Truncated {
		next.cursor = q.Hits[len(q.Hits)-1].key()
	} else {
		next.Page++
		next.cursor = searchKey{}
	}
	return &next
}

func (q *Search) sourceWindow(source string, count int) (int, int) {
	if q.ends == nil {
		q.ends = make(map[string]int)
	}
	if !q.continuing {
		q.ends[source] = count
	}
	return q.window(min(count, q.ends[source]))
}

// IncludesRoom never prompts for a newly created or previously skipped room.
func (q *Search) IncludesRoom(slot int) bool {
	_, ok := q.ends[fmt.Sprintf("room %d", slot)]
	return !q.continuing || ok
}

var errFilter = errors.New("Use a keyword, from:name, after:date or before:date. Dates use YYYY-MM-DD or RFC3339.")
var errScope = errors.New("Use scope:current, scope:private, scope:rooms or scope:all.")

func ParseSearch(args string) (*Search, error) {
	args = strings.TrimSpace(args)
	if !textsafe.Printable(args, 4096) {
		return nil, errFilter
	}
	q := &Search{Page: 1, Scope: "current"}
	var words []string
	seen := make(map[string]bool)
	for args != "" {
		token, rest, _ := strings.Cut(args, " ")
		key, value, has := strings.Cut(token, ":")
		if !has || (key != "scope" && key != "from" && key != "after" && key != "before" && key != "page") {
			words = append(words, token)
			args = strings.TrimSpace(rest)
			continue
		}
		if key == "from" && strings.HasPrefix(value, "\"") {
			raw := args[len("from:"):]
			s, err := strconv.QuotedPrefix(raw)
			if err != nil || len(s) < len(raw) && raw[len(s)] != ' ' {
				return nil, errFilter
			}
			value, err = strconv.Unquote(s)
			if err != nil || !textsafe.Printable(value, 96) {
				return nil, errFilter
			}
			rest = raw[len(s):]
		}
		args = strings.TrimSpace(rest)
		if value == "" || seen[key] {
			return nil, errFilter
		}
		seen[key] = true
		switch key {
		case "scope":
			switch value {
			case "current", "private", "rooms", "all":
				q.Scope = value
			default:
				return nil, errScope
			}
		case "page":
			n, err := strconv.ParseUint(value, 10, strconv.IntSize)
			if err != nil || n == 0 || n > math.MaxInt/searchWindow {
				return nil, errors.New("Use page:1 or a larger page number.")
			}
			q.Page = int(n)
		case "from":
			q.from = value
		case "after", "before":
			t, err := time.ParseInLocation(time.DateOnly, value, time.Local)
			if err != nil {
				t, err = time.Parse(time.RFC3339, value)
				if err != nil {
					return nil, errFilter
				}
			} else if key == "before" {
				t = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
			}
			if key == "after" {
				q.after = t
			} else {
				q.before = t
			}
		}
	}
	q.keyword = strings.ToLower(strings.Join(words, " "))
	if q.keyword == "" && q.from == "" && q.after.IsZero() && q.before.IsZero() {
		return nil, errFilter
	}
	if !q.before.IsZero() && q.after.After(q.before) {
		return nil, errors.New("The start date is later than the end date.")
	}
	return q, nil
}

func (q *Search) window(count int) (int, int) {
	end := max(0, count-(q.Page-1)*searchWindow)
	first := max(0, end-searchWindow)
	q.Older = q.Older || first > 0
	return first, end
}

func (q *Search) consider(hit SearchHit, author, name, alias string, self bool) {
	if q.cursor.source != "" && !q.cursor.precedes(hit.key()) {
		return
	}
	if !q.after.IsZero() || !q.before.IsZero() {
		t := time.UnixMilli(hit.At)
		if hit.At == 0 || t.Before(q.after) || !q.before.IsZero() && t.After(q.before) {
			return
		}
	}
	if q.keyword != "" {
		lower := strings.ToLower(hit.Text)
		pos := strings.Index(lower, q.keyword)
		if pos < 0 {
			return
		}
		// Case folding may change the byte width of a rune.
		if start := utf8.RuneCountInString(lower[:pos]) - 16; start > 0 {
			hit.Text = "…" + string([]rune(hit.Text)[start:])
		}
	}
	nick := Nickname(author)
	if f := q.from; f != "" {
		if strings.EqualFold(f, "me") {
			if !self {
				return
			}
		} else if len(f) == 52 || strings.HasPrefix(f, "#") {
			if f != author && f != "#"+author[len(author)-8:] {
				return
			}
		} else if !strings.EqualFold(f, nick) && !strings.EqualFold(f, alias) && !strings.EqualFold(f, name) {
			return
		}
	}
	hit.Sender = nick
	if self {
		hit.Sender = "Me"
	} else if name != "" {
		hit.Sender = snippet(name, 20)
	}
	hit.Text = snippet(hit.Text, 64)
	i := 0
	for i < len(q.Hits) && !hit.key().precedes(q.Hits[i].key()) {
		i++
	}
	q.Hits = slices.Insert(q.Hits, i, hit)
	if len(q.Hits) > searchLimit {
		q.Truncated = true
		q.Hits[searchLimit] = SearchHit{}
		q.Hits = q.Hits[:searchLimit]
	}
}

// Search only verified contacts from this unlocked client. Never change
// selection or acknowledge messages while inspecting local history.
func (n *Client) Search(q *Search) error {
	if n == nil || n.vault == nil || n.ctx.Err() != nil {
		return ErrHistoryLocked
	}
	n.mu.Lock()
	var ids []string
	switch q.Scope {
	case "current":
		if n.known[n.focus] {
			ids = append(ids, n.focus)
		}
	case "private", "all":
		for id := range n.known {
			ids = append(ids, id)
		}
	default:
		n.mu.Unlock()
		return errScope
	}
	n.mu.Unlock()
	if len(ids) == 0 && q.Scope == "current" {
		return errors.New("Select a contact or use scope:private.")
	}
	slices.Sort(ids)
	friends := n.Snapshot().Friends
	for _, id := range ids {
		if _, ok := q.ends[id]; q.continuing && !ok {
			if q.Scope == "current" {
				return errors.New("Contact changed. Start a new search.")
			}
			continue
		}
		contact, ok := friends[id]
		if !ok {
			continue
		}
		label := "private #" + id[len(id)-8:]
		err := n.vault.View(func(tx *history.Tx) error {
			var log directLog
			if ok, err := tx.Get("log/"+id, &log); err != nil || !ok || !log.Verified {
				return history.ErrLocked
			}
			first, end := q.sourceWindow(id, log.Count)
			for i := end; i > first; i-- {
				if n.ctx.Err() != nil {
					return ErrHistoryLocked
				}
				row, err := readDirect(tx, id, i)
				if err != nil {
					return err
				}
				if err = n.displayDirect(tx, id, &row); err != nil {
					return err
				}
				if row.Deleted || row.Hidden || row.Recalled {
					continue
				}
				author, alias := id, contact.Alias
				if row.Sent {
					author, alias = n.Self(), ""
				}
				q.consider(SearchHit{source: id, Conversation: label, Number: i, At: row.At, Text: row.Text}, author, row.Name, alias, row.Sent)
			}
			return nil
		})
		if err != nil {
			return errors.New("Private history unavailable. Check storage.")
		}
	}
	return nil
}

func (r *Room) Search(q *Search, slot int) error {
	if r == nil || r.ctx.Err() != nil {
		return ErrHistoryLocked
	}
	if q.Scope != "current" && q.Scope != "rooms" && q.Scope != "all" {
		return errScope
	}
	label := fmt.Sprintf("room %d", slot)
	first, end := q.sourceWindow(label, r.Count())
	for i := end; i > first; i-- {
		r.mu.Lock()
		if r.ctx.Err() != nil || r.damaged {
			r.mu.Unlock()
			return ErrHistoryLocked
		}
		p, err := r.read(i - 1)
		if err == nil {
			err = r.displayPost(&p, i)
		}
		if err != nil {
			err = r.corrupt()
		}
		r.mu.Unlock()
		if err != nil {
			return fmt.Errorf("Room history unavailable. Sync and writes stopped. Check storage. %w", err)
		}
		if p.Deleted || p.Hidden || p.Recalled {
			continue
		}
		q.consider(SearchHit{source: label, Conversation: label, Number: i, At: p.At, Text: p.Text}, p.Author, p.Name, "", p.Author == r.self)
	}
	return nil
}
