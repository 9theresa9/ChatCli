package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type draft struct {
	offer     Packet
	data      []byte
	thumbnail string
	batch     []draft
}

func fileDraft(name string, data []byte, clipboard bool) (draft, error) {
	if len(data) == 0 || len(data) > Limit {
		return draft{}, errors.New("Use a file from 1 byte to 8 MiB.")
	}
	img, err := decodePicture(name, data)
	if err != nil {
		return draft{}, err
	}
	var thumb string
	if clipboard {
		// Strip metadata, trailing data and unused clipboard allocation.
		var out bytes.Buffer
		if png.Encode(&out, img) != nil || out.Len() > Limit {
			return draft{}, errors.New("Clipboard PNG exceeds 8 MiB.")
		}
		clear(data)
		data = out.Bytes()
		thumb = thumbnail(img, true)
	}
	p := Packet{ID: hex.EncodeToString(randBytes()), Op: "offer", Name: name, Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	return draft{offer: p, data: data, thumbnail: thumb}, nil
}

func (h *Hub) Prepare(path string) (func(), error) {
	return h.prepare(func(scope string, limit int) (draft, error) {
		name, src, n, err := openSource(path, limit)
		if err != nil {
			return draft{}, err
		}
		defer src.Close()
		if n > Limit {
			if pictureFormat(name) != "" {
				return draft{}, errors.New("Pictures are limited to 8 MiB.")
			}
			offer := Packet{ID: hex.EncodeToString(randBytes()), Name: name, Size: n, Op: "offer"}
			p, err := h.snapshotLarge(scope, offer, src)
			return draft{offer: p}, err
		}
		data := make([]byte, n)
		if _, err = io.ReadFull(src, data); err != nil {
			return draft{}, errors.New("Cannot read local file.")
		}
		return fileDraft(name, data, false)
	})
}

func (h *Hub) PreparePNG(read func() ([]byte, error)) (func(), error) {
	return h.prepare(func(string, int) (draft, error) {
		data, err := read()
		if err != nil {
			return draft{}, err
		}
		return fileDraft("clipboard.png", data, true)
	})
}

var errFolder = errors.New("Choose a local absolute folder containing only 1..16 regular files, 8 MiB total. No links, hidden files or nested folders.")

// Never follow links, traverse subdirectories or silently skip an entry.
// Bound the directory read itself as well as the combined snapshot.
func (h *Hub) PrepareFolder(path string) (func(), error) {
	path = strings.TrimSpace(path)
	if len(path) > 1 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if !filepath.IsAbs(path) || strings.HasPrefix(strings.ReplaceAll(path, "\\", "/"), "//") || strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":") {
		return nil, errFolder
	}
	h.mu.Lock()
	ok := h.durable()
	h.mu.Unlock()
	if !ok {
		return nil, errors.New("Folder batches require a verified private chat.")
	}
	return h.prepare(func(string, int) (draft, error) {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return draft{}, errFolder
		}
		root, err := os.OpenRoot(path)
		if err != nil {
			return draft{}, errFolder
		}
		defer root.Close()
		dir, err := root.Open(".")
		if err != nil {
			return draft{}, errFolder
		}
		defer dir.Close()
		check, err := dir.Stat()
		if err != nil || !os.SameFile(info, check) {
			return draft{}, errFolder
		}
		names, err := dir.Readdirnames(queueLimit + 1)
		if err != nil || len(names) == 0 || len(names) > queueLimit {
			return draft{}, errFolder
		}
		sort.Strings(names)
		var d draft
		var lines []string
		total := 0
		for _, name := range names {
			item, err := readEntry(root, name, Limit-total)
			if err != nil {
				return draft{}, err
			}
			total += len(item.data)
			d.batch = append(d.batch, item)
			lines = append(lines, fmt.Sprintf("%s (%d bytes)", name, len(item.data)))
		}
		d.thumbnail = strings.Join(lines, "\n") + fmt.Sprintf("\nQueue all %d files (%d bytes)? /confirm or /cancel", len(names), total)
		return d, nil
	})
}

func readEntry(root *os.Root, name string, remaining int) (draft, error) {
	if !safeName(name) {
		return draft{}, errFolder
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > int64(remaining) {
		return draft{}, errFolder
	}
	f, err := root.Open(name)
	if err != nil {
		return draft{}, errFolder
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		return draft{}, errFolder
	}
	data := make([]byte, int(info.Size()))
	if _, err := io.ReadFull(f, data); err != nil {
		return draft{}, errFolder
	}
	return fileDraft(name, data, false)
}

func (h *Hub) confirmBatch(j *job) error {
	if !h.durable() {
		return errFolder
	}
	existing := h.outgoing()
	var q []queuedFile
	if existing != nil && existing.confirmed {
		q = append(q, existing.queued())
		q = append(q, h.waiting...)
	}
	if len(q)+len(j.batch) > queueLimit {
		return errors.New("Not enough queue slots. Cancel pending items first.")
	}
	err := h.vault.Update(func(tx *history.Tx) error {
		for _, item := range j.batch {
			p := item.offer
			n, err := tx.AddFile(h.scope, h.scope, p.Name, true, pictureFormat(p.Name) != "", item.data)
			if err != nil {
				return err
			}
			q = append(q, queuedFile{Offer: p, Number: n, Created: time.Now().UnixMilli()})
		}
		return tx.Put("offer/"+h.scope, outbox{q[0], q[1:]})
	})
	if err != nil {
		return errors.New("Folder not queued. Check storage.")
	}
	h.cancelPreview()
	if existing == nil || !existing.confirmed {
		h.setOutgoing(q[0].job())
	}
	h.waiting = q[1:]
	return nil
}

func (s *stream) progress(total int, now time.Time) string {
	elapsed := now.Sub(s.started).Seconds()
	if s.started.IsZero() || elapsed < 0.25 || s.offset <= s.from {
		return ""
	}
	rate := float64(s.offset-s.from) / elapsed
	return fmt.Sprintf("  %.1f KiB/s ETA %.0fs", rate/1024, float64(total-s.offset)/rate)
}
