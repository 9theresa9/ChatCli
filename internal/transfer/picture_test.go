package transfer

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/history"
)

func sample(t *testing.T, kind string, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, w, h))
	var err error
	switch kind {
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "gif":
		err = gif.Encode(&b, img, nil)
	default:
		err = png.Encode(&b, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPictureGate(t *testing.T) {
	p := sample(t, "png", 2, 2)
	j := sample(t, "jpeg", 2, 2)
	for _, c := range []struct {
		name string
		data []byte
		ok   bool
	}{
		{"猫.PnG", p, true}, {"photo.jpg", j, true}, {"photo.JPEG", j, true}, {"anim.GIF", sample(t, "gif", 2, 2), true}, {"notes.bin", []byte("abc"), true},
		{"wrong.jpg", p, false}, {"invalid.png", []byte("not an image"), false}, {"short.png", p[:len(p)-12], false},
		{"wrong.gif", j, false}, {"blank.JPEG", []byte{1}, false}, {"long.png", sample(t, "png", 8193, 1), false}, {"large.png", sample(t, "png", 4001, 2000), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, c.name)
			if err := os.WriteFile(path, c.data, 0600); err != nil {
				t.Fatal(err)
			}
			h := New(dir)
			link := h.Attach("peer")
			defer link.Close()
			work, e := h.Prepare(path)
			if e != nil {
				t.Fatal(e)
			}
			work()
			h.Confirm()
			if (link.Next() != nil) != c.ok {
				t.Fatalf("wrong offer decision: %s", h.Status())
			}
			if !c.ok && !strings.Contains(h.Status(), "Image rejected") {
				t.Fatal(h.Status())
			}
		})
	}
}
func TestRejectIncomingInvalidPicture(t *testing.T) {
	h := New(t.TempDir())
	link := h.Attach("peer")
	defer link.Close()
	raw := []byte("invalid")
	id := strings.Repeat("a", 32)
	link.Receive(&Packet{ID: id, Op: "offer", Name: "bad.png", Size: len(raw), Digest: fmt.Sprintf("%x", sha256.Sum256(raw))})
	h.Answer(1, true)
	link.Next()
	link.Receive(&Packet{ID: id, Op: "data", Data: raw})
	if p := link.Next(); p == nil || p.Op != "cancel" || h.Saved() != "" {
		t.Fatal("invalid picture accepted")
	}
}

func TestLegacyPictureOffer(t *testing.T) {
	dir := t.TempDir()
	vault, e := history.Create(filepath.Join(dir, "private.db"), []byte("synthetic pass"), []byte("fixture"))
	if e != nil {
		t.Fatal(e)
	}
	defer vault.Close()
	if e = vault.Index(nil); e != nil {
		t.Fatal(e)
	}
	for _, valid := range []bool{false, true} {
		scope := fmt.Sprint("peer-", valid)
		data := []byte("old invalid fixture")
		if valid {
			data = sample(t, "png", 4, 4)
		}
		offer := Packet{ID: strings.Repeat("1", 32), Name: "old.png", Op: "offer", Size: len(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
		if e = vault.Update(func(tx *history.Tx) error {
			n, e := tx.AddFile(scope, scope, offer.Name, true, valid, data)
			if e != nil {
				return e
			}
			return tx.Put("offer/"+scope, queuedFile{Offer: offer, Number: n})
		}); e != nil {
			t.Fatal(e)
		}
		h := Archived(dir, vault, false)
		if e = h.Focus(scope); e != nil {
			t.Fatal(e)
		}
		l := h.Attach(scope)
		if (l.Next() != nil) != valid {
			t.Fatal("legacy queue", valid)
		}
		if !strings.Contains(h.Catalog("/files", "", true), "old.png") {
			t.Fatal("old archive removed")
		}
		l.Close()
	}
}
