package identity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyProfileAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	b, _, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "profile.json")
	if err = os.WriteFile(path, []byte(`{"Color":8,"Friends":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	restored, _, err := Open(dir)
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
	if _, _, err = Open(dir); err == nil {
		t.Fatal("silently reset malformed profile")
	}
}
