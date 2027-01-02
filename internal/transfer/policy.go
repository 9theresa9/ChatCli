package transfer

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

type filePolicy struct{ MiB, Days int }

func (p filePolicy) limit() int {
	if p.MiB == 32 || p.MiB == 64 {
		return p.MiB << 20
	}
	return Limit
}

// Called on opening a conversation. An unfinished send was never confirmed.
// Receive progress remains reusable until its checkpoint expires.
func (h *Hub) loadPolicy() error {
	if h.vault == nil || h.scope == "" {
		return nil
	}
	var cfg filePolicy
	var cleanup bool
	err := h.vault.View(func(tx *history.Tx) error {
		if _, err := tx.Get("file-policy/"+h.scope, &cfg); err != nil {
			return err
		}
		if cfg.Days < 0 || cfg.Days > 3650 {
			return history.ErrLocked
		}
		for _, sent := range []bool{true, false} {
			var f largeFile
			ok, err := tx.Get(streamSlot(h.scope, sent), &f)
			if err != nil {
				return err
			}
			if ok && (sent || f.Until <= time.Now().Unix()) {
				cleanup = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if cleanup {
		err = h.vault.Update(func(tx *history.Tx) error {
			if err := discardLarge(tx, h.scope, true, ""); err != nil {
				return err
			}
			var f largeFile
			if ok, err := tx.Get(streamSlot(h.scope, false), &f); err != nil || !ok || f.Until > time.Now().Unix() {
				return err
			}
			return discardLarge(tx, h.scope, false, "")
		})
		if err != nil {
			return err
		}
	}
	h.policy = cfg
	h.cleaned = ""
	return nil
}

func (h *Hub) Policy(cmd, arg string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.vault == nil || h.scope == "" {
		return "Unlock a conversation first."
	}
	cfg := h.policy
	arg = strings.TrimSpace(arg)
	switch cmd {
	case "/filelimit":
		if !h.durable() {
			return "Only private direct transfers support larger files."
		}
		if arg == "" {
			return fmt.Sprintf("File limit: %d MiB. /filelimit 8|32|64 on both peers.", cfg.limit()>>20)
		}
		if arg != "8" && arg != "32" && arg != "64" {
			return "Use /filelimit 8|32|64."
		}
		cfg.MiB, _ = strconv.Atoi(arg)
		if h.active != nil || h.extra != nil || h.reading {
			return "Finish or cancel outstanding transfers before changing limits."
		}
	case "/fileexpiry":
		if arg == "" {
			if cfg.Days == 0 {
				return "File expiry off. Use /fileexpiry DAYS confirm (1..3650)."
			}
			return fmt.Sprintf("Local attachment expiry: %d days. /fileexpiry off", cfg.Days)
		}
		if arg == "off" {
			cfg.Days = 0
		} else {
			days, ok := strings.CutSuffix(arg, " confirm")
			n, err := strconv.Atoi(days)
			if !ok || err != nil || n < 1 || n > 3650 {
				return "Use /fileexpiry DAYS confirm (1..3650) or /fileexpiry off. Local files only."
			}
			cfg.Days = n
		}
	default:
		return "Unknown file setting."
	}
	if h.vault.Update(func(tx *history.Tx) error { return tx.Put("file-policy/"+h.scope, cfg) }) != nil {
		return "Cannot save file settings."
	}
	h.policy = cfg
	h.cleaned = ""
	if h.expireFiles(time.Now()) != nil {
		return "Settings saved. Cannot clean expired attachments."
	}
	return "Local file settings saved."
}

// Keep stable archive numbers. Large blocks are private to a single file,
// unlike older encrypted shards that can contain several attachments.
func removeFile(tx *history.Tx, scope string, n int) error {
	a, err := tx.Info(scope, n)
	if err != nil || a.Name == "" {
		return err
	}
	if a.Size > Limit {
		info, err := streamInfo(tx, scope, n)
		if err != nil {
			return err
		}
		if err := dropBlocks(tx, info.Key, info.Size); err != nil {
			return err
		}
	}
	return tx.Put(fileKey(scope, n), history.Attachment{Number: n})
}

func fileDay(tx *history.Tx, scope string, a history.Attachment) (string, error) {
	if a.Size <= Limit {
		return archiveDate(a.Ref.Path), nil
	}
	info, err := streamInfo(tx, scope, a.Number)
	return info.Day, err
}

func (h *Hub) expireFiles(now time.Time) error {
	day := now.Format("060102")
	if h.policy.Days == 0 || h.cleaned == day {
		return nil
	}
	cutoff := now.AddDate(0, 0, -h.policy.Days).Format("060102")
	pending := make(map[int]bool)
	if j := h.outgoing(); j != nil {
		pending[j.number] = true
	}
	for _, q := range h.waiting {
		pending[q.Number] = true
	}
	for _, q := range h.roomQueue {
		pending[q.Number] = true
	}
	err := h.vault.Update(func(tx *history.Tx) error {
		total, err := tx.FileCount(h.scope)
		if err != nil {
			return err
		}
		for n := 1; n <= total; n++ {
			if pending[n] {
				continue
			}
			a, err := tx.Info(h.scope, n)
			if err != nil {
				return err
			}
			if a.Name == "" {
				continue
			}
			d, err := fileDay(tx, h.scope, a)
			if err != nil {
				return err
			}
			if len(d) == 6 && d <= cutoff {
				if err := removeFile(tx, h.scope, n); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		h.cleaned = day
	}
	return err
}

type fileFilter struct{ kind, day, peer string }

func parseFiles(arg string) (int, fileFilter, bool) {
	var filter fileFilter
	n := 0
	for _, token := range strings.Fields(arg) {
		key, value, ok := strings.Cut(token, ":")
		switch {
		case !ok && n == 0:
			var err error
			n, err = strconv.Atoi(key)
			if err != nil || n < 1 {
				return 0, filter, false
			}
		case key == "type" && filter.kind == "" && (value == "picture" || value == "file"):
			filter.kind = value
		case key == "date" && filter.day == "":
			day, err := time.Parse("2006-01-02", value)
			if err != nil || day.Year() < 2000 || day.Year() > 2099 {
				return 0, filter, false
			}
			filter.day = day.Format("060102")
		case key == "peer" && filter.peer == "" && value != "":
			filter.peer = value
		default:
			return 0, filter, false
		}
	}
	return n, filter, true
}
func (q fileFilter) match(a history.Attachment, day string) bool {
	kind := "file"
	if pictureFormat(a.Name) != "" {
		kind = "picture"
	}
	return (q.kind == "" || q.kind == kind) && (q.day == "" || q.day == day) && (q.peer == "" || q.peer == a.Peer)
}
