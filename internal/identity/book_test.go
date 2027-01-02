package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newDevice(t *testing.T) *Book {
	t.Helper()
	b, _, err := Simulation()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLegacyProfileAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, newDevice(t).Self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "profile.json")
	if err = os.WriteFile(path, []byte(`{"Color":8,"Friends":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(dir, b.Self)
	if err != nil || restored.Self != b.Self || restored.Snapshot().Color != 8 {
		t.Fatal("could not restore existing device")
	}
	p := restored.Snapshot()
	p.Friends["invalid"] = Contact{Alias: "not persisted"}
	if len(restored.Snapshot().Friends) != 0 {
		t.Fatal("snapshot mutated active book")
	}
	if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(dir, b.Self); err == nil {
		t.Fatal("silently reset malformed profile")
	}
}

func TestSaveOwnsFriends(t *testing.T) {
	disk, err := Open(t.TempDir(), newDevice(t).Self)
	if err != nil {
		t.Fatal(err)
	}
	sim, _, err := Simulation()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []*Book{disk, sim} {
		p := b.Snapshot()
		id := disk.Self.String()
		if b == disk {
			id = sim.Self.String()
		}
		friend := Contact{Alias: "friend", Color: 2}
		p.Friends[id] = friend
		if !b.Save(p) {
			t.Fatal("save failed")
		}
		delete(p.Friends, id)
		if b.Snapshot().Friends[id] != friend {
			t.Fatal("saved book retained caller's map")
		}
	}
}

func TestConcurrentSaveMatchesDisk(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, newDevice(t).Self)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan bool, 2)
	for _, color := range []int{2, 3} {
		go func() {
			<-start
			results <- b.Save(Profile{Color: color, Friends: map[string]Contact{}})
		}()
	}
	close(start)
	first, second := <-results, <-results
	if !first || !second {
		t.Fatal("concurrent save failed")
	}
	reopened, err := Open(dir, b.Self)
	if err != nil {
		t.Fatal(err)
	}
	if live, disk := b.Snapshot().Color, reopened.Snapshot().Color; live != disk || (live != 2 && live != 3) {
		t.Fatalf("live color %d, disk color %d", live, disk)
	}
}

func TestSaveFailureKeepsSnapshot(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, newDevice(t).Self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(b.path, 0700); err != nil {
		t.Fatal(err)
	}
	p := b.Snapshot()
	p.Color = 2
	if b.Save(p) || b.Snapshot().Color != 1 {
		t.Fatal("published profile after failed rename")
	}
}

func TestProfileSizeLimit(t *testing.T) {
	dir := t.TempDir()
	raw := append([]byte(`{"Color":1,"Friends":{}}`), []byte(strings.Repeat(" ", 65536))...)
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, newDevice(t).Self); err == nil {
		t.Fatal("read oversized profile")
	}
}
