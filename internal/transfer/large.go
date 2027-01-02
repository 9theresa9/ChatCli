package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
)

const (
	maxLarge   = 64 << 20
	largeQuota = 256 << 20
	usageKey   = "large/usage"
)

var errQuota = errors.New("Large attachment quota exhausted. Delete local large files first.")

// The vault authenticates each block independently. The reservation covers
// both in-flight and completed bytes, shared across all private contacts.
type largeFile struct {
	Offer  Packet
	Key    string
	Offset int
	Until  int64
}

func streamSlot(scope string, sent bool) string {
	return fmt.Sprintf("large/staging/%t/%s", sent, scope)
}
func blockKey(key string, offset int) string {
	return fmt.Sprintf("large/block/%s/%d", key, offset/blockSize)
}
func validLarge(p Packet) bool {
	return p.Size > Limit && pictureFormat(p.Name) == "" && !p.Broadcast && validSize(p, maxLarge)
}

func sameFileOffer(a, b Packet) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Size == b.Size && a.Digest == b.Digest
}

func reserve(tx *history.Tx, delta int) error {
	var used int
	if _, err := tx.Get(usageKey, &used); err != nil {
		return err
	}
	if used < 0 || used > largeQuota || used+delta < 0 {
		return history.ErrLocked
	}
	if used+delta > largeQuota {
		return errQuota
	}
	return tx.Put(usageKey, used+delta)
}

func dropBlocks(tx *history.Tx, key string, size int) error {
	if len(key) != 32 || size <= Limit || size > maxLarge {
		return history.ErrLocked
	}
	for off := 0; off < size; off += blockSize {
		if err := tx.Remove(blockKey(key, off)); err != nil {
			return err
		}
	}
	return reserve(tx, -size)
}

func discardLarge(tx *history.Tx, scope string, sent bool, id string) error {
	slot := streamSlot(scope, sent)
	var f largeFile
	ok, err := tx.Get(slot, &f)
	if err != nil || !ok || id != "" && f.Offer.ID != id {
		return err
	}
	if err := dropBlocks(tx, f.Key, f.Offer.Size); err != nil {
		return err
	}
	return tx.Remove(slot)
}

// A staged item owns a random local block namespace. The sender's offer ID
// is never a storage key for user data.
func (h *Hub) stageLarge(scope string, offer Packet, sent bool) (largeFile, error) {
	var f largeFile
	err := h.vault.Update(func(tx *history.Tx) error {
		slot := streamSlot(scope, sent)
		ok, err := tx.Get(slot, &f)
		if err != nil {
			return err
		}
		if ok && !sent && f.Until > time.Now().Unix() && sameFileOffer(offer, f.Offer) {
			if f.Offset < 0 || f.Offset >= offer.Size || f.Offset%Chunk != 0 || len(f.Key) != 32 {
				return history.ErrLocked
			}
			return nil
		}
		if ok {
			if err := discardLarge(tx, scope, sent, ""); err != nil {
				return err
			}
		}
		if err := reserve(tx, offer.Size); err != nil {
			return err
		}
		f = largeFile{Offer: offer, Key: hex.EncodeToString(randBytes()), Until: time.Now().Add(7 * 24 * time.Hour).Unix()}
		return tx.Put(slot, f)
	})
	return f, err
}

func writeLarge(tx *history.Tx, scope string, sent bool, f largeFile, buf []byte) error {
	slot := streamSlot(scope, sent)
	var current largeFile
	ok, err := tx.Get(slot, &current)
	start := f.Offset - len(buf)
	if err != nil || !ok || current.Key != f.Key || start < 0 || start%blockSize != 0 || len(buf) > blockSize || current.Offset < start || current.Offset > f.Offset || f.Offset > f.Offer.Size {
		return history.ErrLocked
	}
	if err := tx.Put(blockKey(f.Key, start), buf); err != nil {
		return err
	}
	f.Until = time.Now().Add(7 * 24 * time.Hour).Unix()
	return tx.Put(slot, f)
}

func readBlock(tx *history.Tx, key string, start, end int) ([]byte, error) {
	var data []byte
	ok, err := tx.Get(blockKey(key, start), &data)
	if err != nil || !ok || len(data) != min(blockSize, end-start) {
		return nil, history.ErrLocked
	}
	return data, nil
}

// streamArchive extends the encrypted catalog entry without changing the
// original one-shard format or raising its decoder's allocation bound.
type streamArchive struct {
	history.Attachment
	Key, Digest, Day string
}

func fileKey(scope string, n int) string { return fmt.Sprintf("file/%s/%d", scope, n) }

func streamInfo(tx *history.Tx, scope string, n int) (streamArchive, error) {
	var a streamArchive
	ok, err := tx.Get(fileKey(scope, n), &a)
	if err != nil || !ok || a.Number != n || len(a.Key) != 32 || len(a.Digest) != 64 || a.Size <= Limit || a.Size > maxLarge {
		return streamArchive{}, history.ErrLocked
	}
	return a, nil
}

func publishLarge(tx *history.Tx, scope string, p Packet, sent bool) (int, error) {
	slot := streamSlot(scope, sent)
	var f largeFile
	ok, err := tx.Get(slot, &f)
	if err != nil || !ok || f.Offer.ID != p.ID || f.Offset != p.Size || f.Offer.Size != p.Size || f.Offer.Digest != p.Digest {
		return 0, history.ErrLocked
	}
	count, err := tx.FileCount(scope)
	if err != nil {
		return 0, err
	}
	n := count + 1
	a := streamArchive{Attachment: history.Attachment{Number: n, Name: p.Name, Peer: scope, Sent: sent, Size: p.Size}, Key: f.Key, Digest: p.Digest, Day: time.Now().Format("060102")}
	if ok, err := tx.Get(fileKey(scope, n), &history.Attachment{}); err != nil || ok {
		return 0, history.ErrLocked
	}
	if err = tx.Put(fileKey(scope, n), a); err != nil {
		return 0, err
	}
	if err = tx.Put("files/"+scope, n); err != nil {
		return 0, err
	}
	return n, tx.Remove(slot)
}

// Snapshot before showing any invitation, one encrypted block per transaction.
// The job owns the reservation until confirmation or cancellation.
func (h *Hub) snapshotLarge(scope string, p Packet, src io.Reader) (Packet, error) {
	f, err := h.stageLarge(scope, p, true)
	if err != nil {
		return Packet{}, err
	}
	buf := make([]byte, blockSize)
	defer clear(buf)
	digest := sha256.New()
	for f.Offset < p.Size {
		h.mu.Lock()
		active := h.scope == scope && h.preview() != nil
		h.mu.Unlock()
		if !active {
			err = errors.New("cancelled")
			break
		}
		block := buf[:min(len(buf), p.Size-f.Offset)]
		if _, err = io.ReadFull(src, block); err != nil {
			break
		}
		digest.Write(block)
		f.Offset += len(block)
		if f.Offset == p.Size {
			p.Digest = hex.EncodeToString(digest.Sum(nil))
			f.Offer = p
		}
		err = h.vault.Update(func(tx *history.Tx) error { return writeLarge(tx, scope, true, f, block) })
		if err != nil {
			break
		}
	}
	if err != nil {
		h.clearLarge(scope, true, p.ID)
		return Packet{}, errors.New("Cannot snapshot large file. Check disk space and source.")
	}
	return p, nil
}

func (h *Hub) clearLarge(scope string, sent bool, id string) error {
	return h.vault.Update(func(tx *history.Tx) error { return discardLarge(tx, scope, sent, id) })
}

type largeStream struct {
	file   largeFile
	digest hash.Hash
	block  []byte
}

// Validate the receiver's claimed prefix against the sender's archived bytes.
// On receive only local authenticated progress is consulted, after acceptance.
func (h *Hub) startLarge(j *job, s *stream, ack *Packet) error {
	var err error
	state := &largeStream{digest: sha256.New()}
	if j.incoming {
		state.file, err = h.stageLarge(h.scope, j.offer, false)
		if err != nil {
			return err
		}
	}
	err = h.vault.View(func(tx *history.Tx) error {
		end := state.file.Offset
		if !j.incoming {
			a, err := streamInfo(tx, h.scope, j.number)
			if err != nil || !a.Sent || a.Size != j.offer.Size || a.Name != j.offer.Name || a.Digest != j.offer.Digest || ack.Offset < 0 || ack.Offset >= a.Size || ack.Offset%Chunk != 0 {
				return history.ErrLocked
			}
			state.file.Key, end = a.Key, ack.Offset
		}
		for off := 0; off < end; off += blockSize {
			size := j.offer.Size
			if j.incoming {
				size = end
			}
			data, err := readBlock(tx, state.file.Key, off, size)
			if err != nil {
				return err
			}
			n := min(len(data), end-off)
			state.digest.Write(data[:n])
			if j.incoming && n < blockSize {
				state.block = append(make([]byte, 0, blockSize), data...)
			}
			clear(data)
		}
		if end != 0 {
			digest := hex.EncodeToString(state.digest.Sum(nil))
			if j.incoming {
				ack.Offset, ack.Digest = end, digest
			} else if ack.Digest != digest {
				return history.ErrLocked
			}
		}
		s.large, s.offset = state, end
		return nil
	})
	return err
}

func (h *Hub) nextLarge(j *job, s *stream) (*Packet, error) {
	state := s.large
	inBlock := s.offset % blockSize
	if len(state.block) == 0 {
		err := h.vault.View(func(tx *history.Tx) error {
			var err error
			state.block, err = readBlock(tx, state.file.Key, s.offset-inBlock, j.offer.Size)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	end := min(inBlock+Chunk, len(state.block))
	p := &Packet{ID: j.offer.ID, Op: "data", Offset: s.offset, Data: state.block[inBlock:end]}
	if end == len(state.block) {
		state.block = nil
	}
	s.offset += len(p.Data)
	if s.offset == j.offer.Size {
		s.phase = phaseAwaitingAck
	}
	return p, nil
}

func (h *Hub) checkpointLarge(s *stream) error {
	if len(s.large.block) == 0 {
		return nil
	}
	s.large.file.Offset = s.offset
	return h.vault.Update(func(tx *history.Tx) error { return writeLarge(tx, h.scope, false, s.large.file, s.large.block) })
}

func (h *Hub) receiveLarge(l *Link, j *job, s *stream, data []byte) {
	state := s.large
	if state.block == nil {
		state.block = make([]byte, 0, blockSize)
	}
	state.block = append(state.block, data...)
	state.digest.Write(data)
	s.offset += len(data)
	if s.offset != j.offer.Size {
		if s.offset == Chunk || len(state.block) == blockSize {
			if h.checkpointLarge(s) != nil {
				h.stop(l, "Cannot save encrypted progress.")
				return
			}
			if len(state.block) == blockSize {
				clear(state.block)
				state.block = state.block[:0]
			}
		}
		return
	}
	if hex.EncodeToString(state.digest.Sum(nil)) != j.offer.Digest {
		h.stop(l, "Checksum mismatch")
		return
	}
	state.file.Offset = s.offset
	var number int
	err := h.vault.Update(func(tx *history.Tx) error {
		if err := writeLarge(tx, h.scope, false, state.file, state.block); err != nil {
			return err
		}
		var err error
		number, err = publishLarge(tx, h.scope, j.offer, false)
		if err != nil {
			return err
		}
		return tx.Put("answer/"+h.scope+"/"+j.offer.ID, "done")
	})
	if err != nil {
		h.stop(l, "Cannot save encrypted file.")
		return
	}
	h.saved = fmt.Sprintf("Encrypted #%d", number)
	l.control = &Packet{ID: j.offer.ID, Op: "done"}
	h.finish(l, completed, "Saved: "+h.saved+"   /files   /export N")
}

func (h *Hub) exportLarge(info streamArchive) string {
	path, err := saveWith(h.dir, info.Name, func(w io.Writer) error {
		return h.vault.View(func(tx *history.Tx) error {
			digest := sha256.New()
			out := io.MultiWriter(w, digest)
			for off := 0; off < info.Size; off += blockSize {
				data, err := readBlock(tx, info.Key, off, info.Size)
				if err != nil {
					return err
				}
				_, err = out.Write(data)
				clear(data)
				if err != nil {
					return err
				}
			}
			if hex.EncodeToString(digest.Sum(nil)) != info.Digest {
				return history.ErrLocked
			}
			return nil
		})
	})
	if err != nil {
		return "Cannot export. Check storage and file integrity."
	}
	return "Plaintext exported: " + displayPath(path)
}
