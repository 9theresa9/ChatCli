package chat

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

const timelineWindow = 20

type timelineEntry struct {
	at   int64
	line string
}

func timelineLine(source string, at int64, text, state string, sent, edited, withdrawn bool) timelineEntry {
	clock := "undated"
	if at > 0 {
		clock = time.UnixMilli(at).Format("2006-01-02 15:04:05")
	}
	direction := "in"
	if sent {
		direction = "out"
	}
	if withdrawn {
		text = recalled
	} else if edited {
		direction += " edited"
	}
	if state != "" {
		direction += " " + state
	}
	return timelineEntry{at, fmt.Sprintf("%s %s [%s] %s", clock, source, direction, snippet(text, 100))}
}

// Timeline merges one bounded window from each log. Mirror numbers are
// device-local and global across contacts. Filter by exact peer ID and an
// active device grant, never by nickname. This read sends no receipts.
func (n *Client) Timeline(id string, page int) (string, error) {
	if n == nil || n.vault == nil || n.ctx.Err() != nil {
		return "", ErrHistoryLocked
	}
	if !validID(id) || id != n.Focus() || page < 1 || page > math.MaxInt/timelineWindow {
		return "", ErrReplyNumber
	}
	skip := (page - 1) * timelineWindow
	var rows []timelineEntry
	var localDeleted, mirrorDeleted, pending int
	var more bool
	err := n.vault.View(func(tx *history.Tx) error {
		var log directLog
		if ok, e := tx.Get("log/"+id, &log); e != nil {
			return e
		} else if !ok || !log.Verified {
			return denied
		}
		var total int
		if _, e := tx.Get("copies", &total); e != nil {
			return e
		}
		if page > 1 && skip >= max(log.Count, total) {
			return ErrReplyNumber
		}
		more = max(log.Count, total)-skip > timelineWindow
		end := log.Count - skip
		for i := max(1, end-timelineWindow+1); i <= end; i++ {
			row, e := readDirect(tx, id, i)
			if e != nil {
				return e
			}
			if row.Deleted {
				localDeleted++
				continue
			}
			if e = n.displayDirect(tx, id, &row); e != nil {
				return e
			}
			if !row.Hidden {
				rows = append(rows, timelineLine(fmt.Sprintf("local #%d", i), row.At, row.Text, row.State, row.Sent, row.Edited, row.Recalled))
			}
		}
		end = total - skip
		for i := max(1, end-timelineWindow+1); i <= end; i++ {
			var row copyRow
			if ok, e := tx.Get(fmt.Sprintf("copy/%d", i), &row); e != nil || !ok {
				return history.ErrLocked
			}
			m := row.Page
			if m.Ref.Peer != id || m.Hidden || !linked(tx, row.Origin) {
				continue
			}
			if m.Deleted {
				if row.Removing {
					pending++
				} else {
					mirrorDeleted++
				}
				continue
			}
			if !validID(row.Origin) {
				return history.ErrLocked
			}
			source := fmt.Sprintf("/mirror %d [%s #%s]", i, Nickname(row.Origin), row.Origin[len(row.Origin)-8:])
			rows = append(rows, timelineLine(source, m.At, m.Text, m.State, m.Sent, m.Edited, m.Recalled))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.SortStableFunc(rows, func(a, b timelineEntry) int { return cmp.Compare(a.at, b.at) })
	lines := []string{fmt.Sprintf("Timeline %d · %s · deleted here %d · deleted at source %d · awaiting source %d", page, Nickname(id), localDeleted, mirrorDeleted, pending)}
	for _, row := range rows {
		lines = append(lines, row.line)
	}
	if len(rows) == 0 {
		lines = append(lines, "No visible messages on this page.")
	}
	if more {
		lines = append(lines, fmt.Sprintf("Older records: /timeline %d", page+1))
	}
	return strings.Join(lines, "\n"), nil
}
