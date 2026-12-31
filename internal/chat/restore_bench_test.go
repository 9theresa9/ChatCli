package chat

import (
	"fmt"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/identity"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// This opt-in benchmark creates real encrypted fixtures in temporary folders.
// Each process starts with an empty in-memory cache. No OS caches are flushed.
func TestHistoryTiming(t *testing.T) {
	bin := os.Getenv("CHATCLI_BENCH_BINARY")
	if bin == "" {
		t.Skip("set CHATCLI_BENCH_BINARY to an absolute executable path")
	}
	pass := []byte("synthetic benchmark")
	for _, count := range []int{100, 5000} {
		dir := t.TempDir()
		r, err := OpenRoom(dir, pass, true, 0)
		checkRoom(t, err)
		checkRoom(t, r.Create("Benchmark"))
		for i := 1; i <= count; i++ {
			checkRoom(t, r.Send(fmt.Sprintf("record-%05d 你好", i)))
		}
		checkRoom(t, r.Close())
		for i := 0; i < 3; i++ {
			start := time.Now()
			r, err = OpenRoom(dir, pass, false, 0)
			checkRoom(t, err)
			elapsed := time.Since(start)
			if r.View(0).Total != count {
				t.Fatal("count")
			}
			start = time.Now()
			for j := 0; j < 100; j++ {
				r.View(count)
				r.View(count / 2)
			}
			t.Logf("n=%d open=%v switch=%v", count, elapsed, time.Since(start)/200)
			checkRoom(t, r.Close())
		}
		cmd := exec.Command("python3", "../../docs/history_timing.py", bin, dir, fmt.Sprint(count))
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		checkRoom(t, cmd.Run())
	}
}

// Each synthetic message is signed with the actual room key. Fixture
// construction batches disk commits, bypassing transport and live ingestion.
func TestMillionSigned(t *testing.T) {
	if os.Getenv("CHATCLI_MILLION") != "1" {
		t.Skip("opt-in")
	}
	const count = 1000001
	dir := t.TempDir()
	pass := []byte("synthetic benchmark")
	r, e := OpenRoom(dir, pass, true, 0)
	checkRoom(t, e)
	checkRoom(t, r.Create("Benchmark"))
	other, _, e := identity.Simulation()
	checkRoom(t, e)
	id := other.Self.String()
	l := r.meta.List
	l.Members[id] = member{Since: 2, Color: 2}
	checkRoom(t, r.sign(l))
	start := time.Now()
	for i := 1; i <= count; {
		batch := make([]history.Entry, 0, 1000)
		for len(batch) < cap(batch) && i <= count {
			p := Post{Group: l.Group, Author: r.self, Version: 2, Seq: uint64(i), Color: 1, Text: time.Now().UTC().Format(stampLayout) + fmt.Sprintf("record-%05d 你好", i)}
			p.Signature, e = r.key.Sign(p.bytes())
			checkRoom(t, e)
			batch = append(batch, history.Entry{Author: r.self, Self: true, Seq: p.Seq, Data: encoded(p), OnAppend: func(tx *history.Tx) error { return r.track(tx, p) }})
			i++
		}
		checkRoom(t, r.store.AppendBatch(batch))
		if i%200000 == 1 {
			t.Log("built", i-1, time.Since(start))
		}
	}
	checkRoom(t, r.Close())
	info, e := os.Stat(filepath.Join(dir, "room.db"))
	checkRoom(t, e)
	var total int64
	filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			f, e := d.Info()
			if e == nil {
				total += f.Size()
			}
		}
		return e
	})
	t.Log("built", time.Since(start), "bytes", info.Size(), "total", total)
	for run := 0; run < 3; run++ {
		runtime.GC()
		start = time.Now()
		r, e = OpenRoom(dir, pass, false, 0)
		checkRoom(t, e)
		t.Log("unlock", time.Since(start))
		if len(r.window) != 0 || r.seq != count {
			t.Fatal("warm or wrong sequence")
		}
		for _, end := range []int{count, count - 50, 500000, 50} {
			start = time.Now()
			v := r.ViewFrom(end-50, end)
			if v.Total != count || len(v.Posts) != 50 || int(v.Posts[49].Seq) != end {
				t.Fatal(end, v.Problem)
			}
			t.Log("50 ending", end, time.Since(start))
		}
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		t.Log("Go heap after GC", ms.HeapAlloc)
		c, other := net.Pipe()
		r.peers[id] = c
		for _, pos := range []int{49999, 999997, 1000000, 1000001} {
			pg, ok := r.page(c, id, 2, pos, 0)
			if !ok || pg.Next != min(count, pos+4) || len(pg.Posts) != min(4, count-pos) {
				t.Fatal("sync", pos)
			}
			for _, p := range pg.Posts {
				checkRoom(t, r.record(p))
			}
		}
		delete(r.peers, id)
		c.Close()
		other.Close()
		if r.store.Count() != count {
			t.Fatal("duplicate")
		}
		if run == 2 {
			start = time.Now()
			checkRoom(t, r.Send("after-million"))
			t.Log("signed append", time.Since(start))
			if r.seq != count+1 || len(r.ViewFrom(count, 0).Posts) != 1 {
				t.Fatal("append")
			}
		}
		checkRoom(t, r.Close())
	}
}
