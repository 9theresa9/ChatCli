package chat

import (
	"bytes"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/network"
	"github.com/libp2p/go-libp2p/core/crypto"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func checkRoom(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func eventuallyRoom(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(24 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("mesh timeout")
}
func online(r *Room) int {
	n := 0
	for _, m := range r.View(0).Members {
		if m.Online {
			n++
		}
	}
	return n
}

type station struct {
	discovery network.Adapter
	*Room
	dir string
	t   *testing.T
}

func (s *station) start() {
	r, e := OpenRoom(s.dir, []byte("test password"), !HasRoom(s.dir), 0)
	checkRoom(s.t, e)
	s.Room = r
	checkRoom(s.t, r.Start(s.discovery))
}
func (s *station) stop() {
	if s.Room != nil {
		checkRoom(s.t, s.Close())
		s.Room = nil
	}
}
func node(t *testing.T, discovery network.Adapter) *station {
	s := &station{dir: t.TempDir(), t: t, discovery: discovery}
	t.Cleanup(s.stop)
	s.start()
	return s
}
func invite(t *testing.T, a, b *station) {
	t.Helper()
	if !a.Confirm(b.self) || !b.Confirm(a.self) {
		t.Fatal("permission")
	}
	eventuallyRoom(t, func() bool { return b.View(0).Owner == a.self })
}
func TestRoomLifecycle(t *testing.T) {
	discovery := network.IsolatedLoopback()
	a := node(t, discovery)
	checkRoom(t, a.Create("可信群"))
	checkRoom(t, a.Send("入群前秘密"))
	b := node(t, discovery)
	b.Confirm(a.self)
	time.Sleep(2300 * time.Millisecond)
	if b.View(0).Owner != "" {
		t.Fatal("unapproved")
	}
	invite(t, a, b)
	checkRoom(t, b.Send("加入后第一条"))
	eventuallyRoom(t, func() bool { return a.View(0).Total == 2 })
	c := node(t, discovery)
	invite(t, a, c)
	eventuallyRoom(t, func() bool { return online(a.Room) == 3 && online(b.Room) == 3 && online(c.Room) == 3 })
	if b.View(0).Total != 1 || c.View(0).Total != 0 {
		t.Fatal("pre-join leak")
	}
	if b.Remove(c.self) == nil {
		t.Fatal("non-owner removal")
	}
	a.stop()
	eventuallyRoom(t, func() bool { return online(b.Room) == 2 })
	checkRoom(t, b.Send("群主离线"))
	eventuallyRoom(t, func() bool { return c.View(0).Total == 1 })
	b.stop()
	checkRoom(t, c.Send("离线补齐"))
	c.stop()
	a.start()
	b.start()
	c.start()
	eventuallyRoom(t, func() bool { return a.View(0).Total == 4 && b.View(0).Total == 3 && c.View(0).Total == 2 })
	c.mu.Lock()
	m, readErr := c.read(0)
	checkRoom(t, readErr)
	e := c.record(m)
	m.Text = "伪造"
	bad := c.record(m)
	m.Seq += 100
	forged := c.record(m)
	c.mu.Unlock()
	if e != nil || bad == nil || forged == nil || c.View(0).Total != 2 {
		t.Fatal("replay or forgery")
	}
	checkRoom(t, a.Remove(c.self))
	eventuallyRoom(t, func() bool { return len(b.View(0).Members) == 2 && online(b.Room) == 2 && online(c.Room) == 1 })
	checkRoom(t, b.Send("撤销后秘密"))
	eventuallyRoom(t, func() bool { return a.View(0).Total == 5 })
	if c.View(0).Total != 2 {
		t.Fatal("revoked delivery")
	}
}
func TestRoomLegacyIsolation(t *testing.T) {
	d := t.TempDir()
	_, legacy, e := identity.Simulation()
	checkRoom(t, e)
	f := filepath.Join(d, "device.key")
	old, e := crypto.MarshalPrivateKey(legacy)
	checkRoom(t, e)
	e = os.WriteFile(f, old, 0600)
	checkRoom(t, e)
	r, e := OpenRoom(d, []byte("legacy test password"), true, 8)
	checkRoom(t, e)
	checkRoom(t, r.Create("不写入明文"))
	checkRoom(t, r.Send("测试中文记录"))
	key := bytes.Clone(r.meta.Key)
	checkRoom(t, r.Close())
	after, e := os.ReadFile(f)
	checkRoom(t, e)
	if !bytes.Equal(old, after) || bytes.Equal(key, old) {
		t.Fatal("legacy changed")
	}
	disk, e := os.ReadFile(filepath.Join(d, "room.db"))
	checkRoom(t, e)
	for _, b := range [][]byte{key, []byte("不写入明文"), []byte("测试中文记录"), []byte(r.self)} {
		if bytes.Contains(disk, b) {
			t.Fatal("plaintext")
		}
	}
}
func TestTenRooms(t *testing.T) {
	if testing.Short() {
		t.Skip("ten loopback nodes")
	}
	discovery := network.IsolatedLoopback()
	a := node(t, discovery)
	checkRoom(t, a.Create("十人"))
	all := []*station{a}
	for i := 1; i < 10; i++ {
		b := node(t, discovery)
		invite(t, a, b)
		all = append(all, b)
	}
	eventuallyRoom(t, func() bool {
		for _, s := range all {
			if online(s.Room) != 10 {
				return false
			}
		}
		return true
	})
	for _, s := range all {
		checkRoom(t, s.Send("十人互发"))
	}
	eventuallyRoom(t, func() bool {
		for _, s := range all {
			if s.View(0).Total != 10 {
				return false
			}
		}
		return true
	})
}

func TestOfflineDuringInvite(t *testing.T) {
	discovery := network.IsolatedLoopback()
	owner := node(t, discovery)
	checkRoom(t, owner.Create("邀请"))
	b := node(t, discovery)
	invite(t, owner, b)
	checkRoom(t, b.Send("旧消息"))
	eventuallyRoom(t, func() bool { return owner.View(0).Total == 1 })
	b.stop()
	c := node(t, discovery)
	invite(t, owner, c)
	owner.stop()
	b.start()
	eventuallyRoom(t, func() bool { return online(b.Room) == 2 && online(c.Room) == 2 })
	checkRoom(t, b.Send("新消息"))
	eventuallyRoom(t, func() bool { return c.View(0).Total > 0 })
	v := c.View(0)
	if v.Total != 1 || v.Posts[0].Text != "新消息" {
		t.Fatal("history boundary")
	}
}

func TestRoomReceipts(t *testing.T) {
	discovery := network.IsolatedLoopback()
	a := node(t, discovery)
	checkRoom(t, a.Create("receipts"))
	b := node(t, discovery)
	invite(t, a, b)
	checkRoom(t, a.Send("first"))
	eventuallyRoom(t, func() bool { v := a.View(0).Posts[0]; return v.Delivered == 1 && v.At > 0 })
	c := node(t, discovery)
	invite(t, a, c)
	eventuallyRoom(t, func() bool { return online(b.Room) == 3 })
	if a.View(0).Posts[0].Read != 0 || c.MarkRead(1) || !b.MarkRead(1) {
		t.Fatal("read boundary")
	}
	eventuallyRoom(t, func() bool { v := a.View(0).Posts[0]; return v.Read == 1 && v.Recipients == 1 })
	checkRoom(t, a.Send("second"))
	eventuallyRoom(t, func() bool { return a.View(0).Posts[1].Delivered == 2 })
	if !c.MarkRead(1) || a.MarkRead(1) {
		t.Fatal("wrong side")
	}
	eventuallyRoom(t, func() bool { return a.View(0).Posts[1].Read == 1 })
	a.stop()
	a.start()
	v := a.View(0).Posts[1]
	if v.Read != 1 || v.Recipients != 2 || v.Text != "second" {
		t.Fatal(v)
	}
}

func TestRoomCloseIdempotent(t *testing.T) {
	r, err := OpenRoom(t.TempDir(), []byte("test password"), true, 0)
	checkRoom(t, err)
	closed := make(chan error, 1)
	go func() { closed <- r.Close() }()
	checkRoom(t, r.Close())
	checkRoom(t, <-closed)
	checkRoom(t, r.Close())
	if r.key != nil || r.meta.Key != nil {
		t.Fatal("room keys retained after close")
	}
}

func TestRoomRejectsWorkDuringShutdown(t *testing.T) {
	r, err := OpenRoom(t.TempDir(), []byte("test password"), true, 0)
	checkRoom(t, err)
	defer r.Close()
	checkRoom(t, r.Create("fixture"))
	// Keep shutdown between cancellation and key release.
	r.wg.Add(1)
	closed := make(chan error, 1)
	go func() { closed <- r.Close() }()
	<-r.ctx.Done()
	if r.Send("late") != denied || r.Confirm("") || r.View(0).Name != "" {
		t.Error("room still available during shutdown")
	}
	r.wg.Done()
	checkRoom(t, <-closed)
	if r.Send("late") != denied || r.Create("again") != denied {
		t.Fatal("closed room accepted work")
	}
}

func TestRoomSearchDamage(t *testing.T) {
	dir := t.TempDir()
	r, e := OpenRoom(dir, []byte("test password"), true, 1)
	checkRoom(t, e)
	defer r.Close()
	checkRoom(t, r.Create("sample"))
	checkRoom(t, r.Send("first"))
	files, e := filepath.Glob(filepath.Join(dir, "data", "*", "Sent", "Chat", "*.enc"))
	checkRoom(t, e)
	if len(files) != 1 {
		t.Fatal(files)
	}
	checkRoom(t, os.Rename(files[0], files[0]+".missing"))
	err := r.Search(mustSearch(t, "first"), 1)
	checkRoom(t, os.Rename(files[0]+".missing", files[0]))
	if err == nil || !r.damaged || r.Send("second") == nil {
		t.Fatal("search failed to stop writes")
	}
}

func TestRoomBacklog(t *testing.T) {
	if os.Getenv("CHATCLI_MEASURE_BACKLOG") != "1" {
		t.Skip("opt-in loopback timing")
	}
	d := network.IsolatedLoopback()
	a := node(t, d)
	checkRoom(t, a.Create("sample"))
	b := node(t, d)
	invite(t, a, b)
	b.stop()
	eventuallyRoom(t, func() bool { return online(a.Room) == 1 })
	const count = 256
	for i := 0; i < count; i++ {
		checkRoom(t, a.Send("synthetic backlog message"))
	}
	b.start()
	deadline := time.Now().Add(24 * time.Second)
	for {
		a.mu.Lock()
		connected := a.peers[b.self] != nil
		a.mu.Unlock()
		if connected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no reconnect")
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	for b.Count() < count && time.Since(start) < 30*time.Second {
		time.Sleep(time.Millisecond)
	}
	if b.Count() != count {
		t.Fatal(b.Count())
	}
	t.Logf("%d records: %v", count, time.Since(start))
}
