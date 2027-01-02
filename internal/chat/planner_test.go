package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
)

// Seed only verified contacts. No discovery or remote peers are involved.
func planPeer(t *testing.T, n *Client) string {
	t.Helper()
	book, _, e := identity.Simulation()
	checkRoom(t, e)
	id := book.Self.String()
	if !strings.HasPrefix(n.Trust(id, "Alice"), "Trusted") {
		t.Fatal("trust")
	}
	n.mu.Lock()
	e = n.remember(id, true)
	n.mu.Unlock()
	checkRoom(t, e)
	return id
}
func TestScheduleRestartAndBinding(t *testing.T) {
	dir := t.TempDir()
	n := mailNode(t, dir, "sender")
	a, b := planPeer(t, n), planPeer(t, n)
	if !n.SelectPeer(a) {
		t.Fatal("select")
	}
	when := time.Now().Add(time.Hour)
	const body = "confidential future message"
	if _, err := n.Plan(b, when, body, 0); err == nil {
		t.Fatal("wrong contact")
	}
	if _, err := n.Plan(a, when, "/delete all confirm", 0); err == nil {
		t.Fatal("command")
	}
	if _, err := n.Plan(a, when, "", 1); err == nil {
		t.Fatal("absent number")
	}
	id, err := n.Plan(a, when, body, 0)
	checkRoom(t, err)
	if _, err = n.Plan(a, when, body, 0); err == nil {
		t.Fatal("duplicate")
	}
	if _, err = n.Agenda(a, true, id); err == nil {
		t.Fatal("wrong task type")
	}
	cancel, err := n.Plan(a, when, "cancel me", 0)
	checkRoom(t, err)
	_, err = n.Agenda(a, false, cancel)
	checkRoom(t, err)
	_, err = n.runDue(when.Add(-time.Minute))
	checkRoom(t, err)
	if len(n.Recent(1)) != 0 {
		t.Fatal("too early")
	}
	checkRoom(t, n.Shutdown())
	raw, err := os.ReadFile(filepath.Join(dir, "private.db"))
	checkRoom(t, err)
	if bytes.Contains(raw, []byte(body)) {
		t.Fatal("plaintext")
	}
	if _, err = n.Plan(a, when, body, 0); err == nil {
		t.Fatal("locked")
	}
	n = mailNode(t, dir, "different name")
	if !n.SelectPeer(b) {
		t.Fatal("restore")
	}
	if _, err = n.Agenda(b, false, id); err == nil {
		t.Fatal("foreign cancellation")
	}
	_, err = n.runDue(when)
	checkRoom(t, err)
	_, err = n.runDue(when)
	checkRoom(t, err)
	if len(n.Recent(3)) != 0 {
		t.Fatal("followed focus")
	}
	n.SelectPeer(a)
	rows := n.Recent(3)
	if len(rows) != 1 || rows[0].Text != body || rows[0].State != "Pending" {
		t.Fatal("delivery", rows)
	}
	if _, err = n.Plan(a, when, "never send", 0); err != nil {
		t.Fatal(err)
	}
	if n.Forget(a) != "Removed" {
		t.Fatal("forget")
	}
	checkRoom(t, n.vault.View(func(tx *history.Tx) error {
		var q plans
		if _, err := tx.Get(planKey, &q); err != nil || len(q.Items) != 0 {
			return history.ErrLocked
		}
		return nil
	}))
}
func TestScheduleCrashReplayAndReminders(t *testing.T) {
	n := mailNode(t, t.TempDir(), "local")
	id := planPeer(t, n)
	n.SelectPeer(id)
	now := time.Now().Add(time.Hour)
	_, err := n.Plan(id, now, "queued before crash", 0)
	checkRoom(t, err)
	var msg directMessage
	checkRoom(t, n.vault.View(func(tx *history.Tx) error {
		var q plans
		if _, e := tx.Get(planKey, &q); e != nil {
			return e
		}
		_, e := tx.Get(q.Items[0].key(), &msg)
		return e
	}))
	// Queue commit succeeded, but the timer record survived a crash.
	_, err = n.persist(id, msg, true, true)
	checkRoom(t, err)
	reminder, err := n.Plan(id, now, "", 1)
	checkRoom(t, err)
	_, err = n.runDue(now)
	checkRoom(t, err)
	_, err = n.runDue(now)
	checkRoom(t, err)
	if len(n.Recent(10)) != 1 {
		t.Fatal("duplicate send")
	}
	if s, e := n.Agenda(id, true, 0); e != nil || !strings.Contains(s, "(due)") || strings.Contains(s, msg.Text) {
		t.Fatal("due reminder", s, e)
	}
	if _, err = n.Agenda(id, true, reminder); err != nil {
		t.Fatal(err)
	}
	if _, err = n.Plan(id, now, "", 1); err != nil {
		t.Fatal(err)
	}
	checkRoom(t, n.Delete(1))
	_, err = n.runDue(now)
	checkRoom(t, err)
	if s, e := n.Agenda(id, true, 0); e != nil || !strings.Contains(s, "No scheduled") {
		t.Fatal("stale reminder", s, e)
	}
}
func TestBoundMessageSelection(t *testing.T) {
	n := mailNode(t, t.TempDir(), "local")
	a, b := planPeer(t, n), planPeer(t, n)
	n.SelectPeer(a)
	first := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	for i, text := range []string{"day one", "day two", "day three"} {
		checkRoom(t, n.saveDirect(a, directMessage{ID: randomID(), At: first.AddDate(0, 0, i).UnixMilli(), Text: text}, false))
	}
	if !n.MarkRead(2) || !n.MarkRead(1) {
		t.Fatal("read")
	}
	if pos, e := n.LastRead(); e != nil || pos != 2 {
		t.Fatal("position", pos, e)
	}
	pick, e := n.SelectMessages(1, 3, "2026-12-31")
	checkRoom(t, e)
	if pick.Numbers() != "2" {
		t.Fatal("wrong day")
	}
	forward, _, e := n.Forward(1, b, nil)
	checkRoom(t, e)
	n.SelectPeer(b)
	n.SelectPeer(a)
	if n.DeleteSelection(pick) == nil {
		t.Fatal("scope changed")
	}
	if _, _, e = n.Forward(1, b, forward); e == nil {
		t.Fatal("stale preview")
	}
	forward, body, e := n.Forward(1, b, nil)
	checkRoom(t, e)
	if !strings.Contains(body, "day one") {
		t.Fatal("bad preview")
	}
	_, _, e = n.Forward(1, b, forward)
	checkRoom(t, e)
	if _, _, e = n.Forward(1, b, forward); e == nil {
		t.Fatal("double forward")
	}
	if rows, err := n.directHistory(b, 0, 2); err != nil || len(rows) != 1 || rows[0].Text != body || n.Focus() != a {
		t.Fatal("wrong destination")
	}
	selection, e := n.SelectMessages(1, 3, "")
	checkRoom(t, e)
	checkRoom(t, n.Delete(2))
	if n.DeleteSelection(selection) == nil || len(n.Recent(3)) != 2 {
		t.Fatal("non-atomic stale selection")
	}
	selection, e = n.SelectMessages(1, 3, "")
	checkRoom(t, e)
	checkRoom(t, n.DeleteSelection(selection))
	if len(n.Recent(3)) != 0 {
		t.Fatal("incomplete deletion")
	}
}

func TestRoomSelectionChecksDisplayedVersion(t *testing.T) {
	r, err := unlockRoom(t.TempDir(), []byte("test passphrase"), true, 1)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("selected"))
	checkRoom(t, r.Send("one"))
	checkRoom(t, r.Send("two"))
	s, err := r.SelectMessages(1, 2, "")
	checkRoom(t, err)
	checkRoom(t, r.Change("edit", 2, "different"))
	if r.DeleteSelection(s) == nil || len(r.View(0).Posts) != 2 {
		t.Fatal("stale room choice")
	}
	s, err = r.SelectMessages(1, 2, "")
	checkRoom(t, err)
	checkRoom(t, r.DeleteSelection(s))
	if len(r.View(0).Posts) != 0 {
		t.Fatal("posts not removed")
	}
}
