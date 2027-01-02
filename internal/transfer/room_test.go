package transfer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func roomFilesForTest(t *testing.T, db *Hub, version uint64, members map[string]uint64) *Hub {
	t.Helper()
	h, err := RoomHub(db.dir, db.vault)
	if err != nil {
		t.Fatal(err)
	}
	h.SetRoster(version, 1, members)
	return h
}

func roomPreview(t *testing.T, h *Hub) {
	t.Helper()
	path := filepath.Join(h.dir, "room.txt")
	if err := os.WriteFile(path, []byte("room snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	read, err := h.Prepare(path)
	if err != nil {
		t.Fatal(err)
	}
	read()
	if !h.Previewing() {
		t.Fatal(h.Status())
	}
}

func TestRoomQueueReopenByAdmissionAndAckReplay(t *testing.T) {
	a := roomFilesForTest(t, privateHub(t), 3, map[string]uint64{"b": 2, "c": 3})
	roomPreview(t, a)
	if a.Confirm() == nil || !strings.Contains(a.Status(), "/confirm all") {
		t.Fatal("default silently expanded recipients")
	}
	if err := a.ConfirmAll(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Queue(), "2 pending") {
		t.Fatal(a.Queue())
	}
	a = roomFilesForTest(t, reloadQueue(t, a), 4, map[string]uint64{"b": 2, "c": 3, "new": 4})
	for _, l := range []*Link{a.AttachAt("b", 3), a.AttachAt("new", 4), a.AttachAt("unknown", 4)} {
		if l.Next() != nil {
			t.Fatal("disclosed to stale/new contact")
		}
		l.Close()
	}
	b := roomFilesForTest(t, privateHub(t), 4, map[string]uint64{"a": 1, "c": 3})
	x, y := a.AttachAt("b", 4), b.AttachAt("a", 4)
	offer := x.Next()
	if offer == nil || !offer.Broadcast {
		t.Fatal("missing offer")
	}
	y.Receive(offer)
	if !b.Incoming() || x.Next() != nil || y.Next() != nil {
		t.Fatal("bypassed consent")
	}
	b.Answer(1, true)
	x.Receive(y.Next())
	y.Receive(x.Next())
	if !strings.Contains(b.Catalog("/files", "", true), "room.txt") {
		t.Fatal(b.Status())
	}
	x.Close()
	y.Close()
	x, y = a.AttachAt("b", 4), b.AttachAt("a", 4)
	y.Receive(x.Next())
	ack := y.Next()
	if ack == nil || ack.Op != "done" || b.Incoming() {
		t.Fatal("lost receipt not replayed")
	}
	x.Receive(ack)
	if !strings.Contains(a.Queue(), "1 pending") || x.Next() != nil {
		t.Fatal("did not advance only b", a.Queue())
	}
	x.Close()
	y.Close()
	changed := a.AttachAt("c", 4)
	if changed.Next() == nil {
		t.Fatal("c outstanding")
	}
	a.SetRoster(6, 1, map[string]uint64{"b": 2, "c": 6})
	changed.Receive(&Packet{Op: "accept", ID: offer.ID})
	if changed.Next() != nil {
		t.Fatal("stale link resumed")
	}
	changed.Close()
	a = roomFilesForTest(t, reloadQueue(t, a), 6, map[string]uint64{"b": 2, "c": 6})
	if len(a.roomQueue) != 0 || a.AttachAt("c", 6).Next() != nil {
		t.Fatal("resent to readmitted member")
	}
}

func TestRoomQueuePreviewEpochBusyDeclineAndCancel(t *testing.T) {
	h := roomFilesForTest(t, privateHub(t), 2, map[string]uint64{"peer": 2})
	roomPreview(t, h)
	h.SetRoster(3, 1, map[string]uint64{"peer": 2, "new": 3})
	if h.ConfirmAll() == nil {
		t.Fatal("confirmed stale preview")
	}
	h.CancelPreview()
	roomPreview(t, h)
	if err := h.ConfirmAll(); err != nil {
		t.Fatal(err)
	}
	l := h.AttachAt("peer", 3)
	defer l.Close()
	p := l.Next()
	if p == nil {
		t.Fatal("missing invitation")
	}
	l.Receive(&Packet{Op: "busy", ID: p.ID})
	if l.Next() != nil || !strings.Contains(h.Queue(), "2 pending") {
		t.Fatal("busy consumed invitation")
	}
	l.retry = time.Time{}
	if l.Next() == nil {
		t.Fatal("busy did not retry")
	}
	l.Receive(&Packet{Op: "cancel", ID: p.ID})
	if l.Next() != nil || !strings.Contains(h.Queue(), "1 pending") {
		t.Fatal("decline not final")
	}
	other := h.AttachAt("new", 3)
	defer other.Close()
	if other.Next() == nil {
		t.Fatal("other peer excluded")
	}
	if err := h.CancelQueued(1); err != nil {
		t.Fatal(err)
	}
	if p := other.Next(); p == nil || p.Op != "cancel" || len(h.roomQueue) != 0 {
		t.Fatal("cancel not sent")
	}
	roomPreview(t, h)
	if err := h.ConfirmAll(); err != nil {
		t.Fatal(err)
	}
	h.SetRoster(5, 5, map[string]uint64{"peer": 2, "new": 3})
	if len(h.roomQueue) != 0 {
		t.Fatal("queued under prior sender admission")
	}
}

func TestRoomQueueTimeoutIsNotConsent(t *testing.T) {
	a := roomFilesForTest(t, privateHub(t), 2, map[string]uint64{"b": 2})
	b := roomFilesForTest(t, privateHub(t), 2, map[string]uint64{"a": 1})
	roomPreview(t, a)
	if err := a.ConfirmAll(); err != nil {
		t.Fatal(err)
	}
	x, y := a.AttachAt("b", 2), b.AttachAt("a", 2)
	defer x.Close()
	defer y.Close()
	offer := x.Next()
	y.Receive(offer)
	a.active.peers[x].last = time.Now().Add(-2 * idle)
	y.Receive(x.Next())
	if len(a.roomQueue) != 1 || b.Incoming() || x.Next() != nil {
		t.Fatal("lost invitation or immediate retry")
	}
	x.retry = time.Time{}
	y.Receive(x.Next())
	b.active.peers[y].last = time.Now().Add(-2 * idle)
	x.Receive(y.Next())
	if len(a.roomQueue) != 1 || b.Incoming() || x.Next() != nil {
		t.Fatal("receiver timeout recorded as decline")
	}
	x.retry = time.Time{}
	y.Receive(x.Next())
	b.Answer(b.serial, false)
	x.Receive(y.Next())
	if len(a.roomQueue) != 0 {
		t.Fatal("explicit decline ignored")
	}
}
