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
	preview := h.preview()
	scope, active, note := h.scope, h.active, h.note
	oldPolicy, cleaned, waiting := h.policy, h.cleaned, h.waiting
	h.waiting = nil
	h.scope, h.active, h.note = peer, nil, ""
	err := h.loadPolicy()
	if err == nil {
		err = h.restore()
	}
	if err == nil {
		err = h.expireFiles(time.Now())
	}
	if err == nil && preview != nil && preview.offer.Size > Limit {
		err = h.clearLarge(scope, true, preview.offer.ID)
	}
	if err != nil {
		h.policy, h.cleaned, h.waiting = oldPolicy, cleaned, waiting
		h.scope, h.active, h.note = scope, active, note
		return err
	}
	if active != nil && active.incoming && !active.confirmed {
		h.invitationChanged()
	}
	if h.active == nil {
		h.waiting = nil
	}
	h.extra = nil
	h.previewError = ""
	clear(h.links)
	h.temporary, h.tempName, h.saved = nil, "", ""
	return nil
}
func (h *Hub) storeFile(scope, peer string, offer Packet, sent bool, data []byte, created int64, roomAnswer string) (int, error) {
	if h.vault == nil {
		return 0, nil
	}
	var n int
	name := offer.Name
	// Prepare and Receive validate the immutable snapshot outside the lock.
	image := pictureFormat(name) != ""
	err := h.vault.Update(func(t *history.Tx) error {
		var e error
		if sent && offer.Size > Limit {
			n, e = publishLarge(t, scope, offer, true)
		} else {
			n, e = t.AddFile(scope, peer, name, sent, image, data)
		}
		if e == nil && roomAnswer != "" {
			return t.Put(roomAnswer, "done")
		}
		if e == nil && !h.group {
			if sent {
				item := queuedFile{offer, n, created, 0}
				if current := h.outgoing(); current != nil && current.confirmed {
					return t.Put("offer/"+scope, outbox{current.queued(), append(h.waiting, item)})
				}
				return t.Put("offer/"+scope, item)
			}
			if err := discardPartial(t, scope, offer.ID); err != nil {
				return err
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
	if h.expireFiles(time.Now()) != nil {
		h.mu.Unlock()
		return "Cannot clean expired attachments."
	}
	scope := h.scope
	data := h.temporary
	name := h.tempName
	h.mu.Unlock()
	arg = strings.TrimSpace(arg)
	n := 0
	var filter fileFilter
	if cmd == "/files" {
		var ok bool
		n, filter, ok = parseFiles(arg)
		if !ok {
			return "Use /files [N] [type:picture|file] [date:YYYY-MM-DD] [peer:ID]."
		}
	} else if arg != "" {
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
		var large streamArchive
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
				i := n
				for ; i > max(0, n-250) && len(rows) < 8; i-- {
					a, e := t.Info(scope, i)
					if e != nil {
						return e
					}
					if a.Name == "" {
						if filter == (fileFilter{}) {
							rows = append(rows, fmt.Sprintf("#%d [deleted]", i))
						}
						continue
					}
					d, err := fileDay(t, scope, a)
					if err != nil {
						return err
					}
					if !filter.match(a, d) {
						continue
					}
					direction := "Received"
					if a.Sent {
						direction = "Sent"
					}
					rows = append(rows, fmt.Sprintf("#%d %s %s %s (%d bytes)", i, d, direction, a.Name, a.Size))
				}
				if i > 0 {
					rows = append(rows, fmt.Sprintf("Earlier: /files %d", i))
				}
				return nil
			}
			info, e := t.Info(scope, n)
			if e != nil {
				return e
			}
			if info.Size > Limit {
				large, e = streamInfo(t, scope, n)
				return e
			}
			a, b, e := t.File(scope, n)
			if e != nil {
				return e
			}
			name, data = a.Name, b
			return nil
		})
		if err == history.ErrFileDeleted {
			return "Could not open deleted file."
		}
		if err != nil {
			return "Could not open encrypted file. Check /files and your backup."
		}
		if large.Key != "" {
			if cmd != "/export" {
				return "Large files support /export N only."
			}
			return h.exportLarge(large)
		}
		if cmd == "/files" {
			if len(rows) == 0 {
				return "No files saved."
			}
			return strings.Join(rows, "\n") + "\n/view N   /export N (plaintext)"
		}
	} else {
		if filter != (fileFilter{}) {
			return "File filters require an encrypted archive."
		}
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

// Delete removes local archive pointers without reusing numbers. The backing
// shards and any exported plaintext are outside this operation.
func (h *Hub) Delete(arg string) string {
	args := strings.Fields(arg)
	if len(args) != 2 || args[1] != "confirm" {
		return "Use /deletefile N confirm or /deletefile all confirm. Exports are separate."
	}
	n, err := strconv.Atoi(args[0])
	all := args[0] == "all"
	if !all && (err != nil || n <= 0) {
		return "Use a file number from /files."
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active != nil || h.extra != nil || h.reading || len(h.roomQueue) != 0 {
		return "Finish or cancel transfers and previews first. Check /queue."
	}
	if h.vault == nil {
		if !all && (n != 1 || h.temporary == nil) {
			return "No such file."
		}
		h.temporary, h.tempName, h.saved = nil, "", ""
		return "Temporary file removed."
	}
	if h.scope == "" {
		return "Select a conversation first."
	}
	err = h.vault.Update(func(tx *history.Tx) error {
		total, err := tx.FileCount(h.scope)
		if err != nil {
			return err
		}
		start, end := n, n
		if all {
			start, end = 1, total
			if err := discardLarge(tx, h.scope, false, ""); err != nil {
				return err
			}
			if err := discardPartial(tx, h.scope, ""); err != nil {
				return err
			}
		}
		if end > total {
			return history.ErrLocked
		}
		for i := start; i <= end; i++ {
			if err := removeFile(tx, h.scope, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "Cannot remove files. Check /files and storage."
	}
	h.saved, h.note = "", ""
	return "Local file entries removed. Exports are separate."
}
