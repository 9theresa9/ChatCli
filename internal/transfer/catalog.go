package transfer

import (
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"strconv"
	"strings"
	"time"
)

func Archived(dir string, s *history.Store, group bool) *Hub {
	h := New(dir)
	h.vault = s
	h.group = group
	if group {
		h.scope = "room"
	}
	return h
}
func (h *Hub) Focus(peer string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.focusLocked(peer)
}

// A queued send can resume from its own archive when selected again.
// Never abandon an accepted receive or an upload outside the hub lock.
func (h *Hub) focusLocked(peer string) error {
	if h.group || h.scope == peer {
		return nil
	}
	out := h.outgoing()
	if out != nil && (out.uploading || out.clearFailed) ||
		h.active != nil && h.active.confirmed && (h.active.incoming || !h.durable()) {
		return errors.New("Transfer busy. Finish or cancel before switching contacts.")
	}
	scope, active, note := h.scope, h.active, h.note
	h.scope, h.active, h.note = peer, nil, ""
	if err := h.restore(); err != nil {
		h.scope, h.active, h.note = scope, active, note
		return err
	}
	if active != nil && active.incoming && !active.confirmed {
		h.invitationChanged()
	}
	clear(h.links)
	h.temporary, h.tempName, h.saved = nil, "", ""
	return nil
}
func (h *Hub) storeFile(scope, peer string, offer Packet, sent bool, data []byte, created int64) (int, error) {
	if h.vault == nil {
		return 0, nil
	}
	var n int
	name := offer.Name
	// Prepare and Receive validate the immutable snapshot outside the lock.
	image := pictureFormat(name) != ""
	err := h.vault.Update(func(t *history.Tx) error {
		var e error
		n, e = t.AddFile(scope, peer, name, sent, image, data)
		if e == nil && !h.group {
			if sent {
				return t.Put("offer/"+scope, queuedFile{offer, n, created, 0})
			}
			return t.Put("answer/"+scope+"/"+offer.ID, "done")
		}
		return e
	})
	return n, err
}

func archiveDate(path string) string {
	parts := strings.SplitN(path, "/", 5)
	if len(parts) == 5 && parts[0] == "data" {
		if _, err := time.Parse("060102", parts[1]); err == nil {
			return parts[1]
		}
	}
	return "[unknown date]"
}

func (h *Hub) Catalog(cmd, arg string, plain bool) string {
	h.mu.Lock()
	scope := h.scope
	data := h.temporary
	name := h.tempName
	h.mu.Unlock()
	arg = strings.TrimSpace(arg)
	n := 0
	if arg != "" {
		v, e := strconv.Atoi(arg)
		if e != nil || v < 1 {
			return "Use a file number from /files."
		}
		n = v
	}
	if cmd == "/export" && n == 0 {
		return "Use /export N to write a plaintext copy."
	}
	if h.vault != nil {
		if scope == "" {
			return "Select a conversation first."
		}
		var rows []string
		err := h.vault.View(func(t *history.Tx) error {
			total, e := t.FileCount(scope)
			if e != nil {
				return e
			}
			if n == 0 {
				n = total
			}
			if cmd == "/files" {
				if n > total {
					return history.ErrLocked
				}
				for i := n; i > max(0, n-8); i-- {
					a, e := t.Info(scope, i)
					if e != nil {
						return e
					}
					direction := "Received"
					if a.Sent {
						direction = "Sent"
					}
					rows = append(rows, fmt.Sprintf("#%d %s %s %s (%d bytes)", i, archiveDate(a.Ref.Path), direction, a.Name, a.Size))
				}
				if n > 8 {
					rows = append(rows, fmt.Sprintf("Earlier: /files %d", n-8))
				}
				return nil
			}
			a, b, e := t.File(scope, n)
			if e != nil {
				return e
			}
			name, data = a.Name, b
			return nil
		})
		if err != nil {
			return "Could not open encrypted file. Check /files and your backup."
		}
		if cmd == "/files" {
			if len(rows) == 0 {
				return "No files saved."
			}
			return strings.Join(rows, "\n") + "\n/view N   /export N (plaintext)"
		}
	} else {
		if len(data) == 0 || n > 1 {
			return "No file in this temporary session."
		}
		if cmd == "/files" {
			return "#1 " + name + " (temporary)"
		}
	}
	if cmd == "/view" {
		return preview(name, data, plain)
	}
	if cmd != "/export" {
		return "Unknown file command"
	}
	path, e := save(h.dir, name, data)
	if e != nil {
		return "Export failed. Check disk space and folder permissions."
	}
	return "Plaintext exported: " + displayPath(path)
}
