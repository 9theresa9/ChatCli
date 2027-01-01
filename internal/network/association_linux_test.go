package network

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNmcliLookupRejectsUnsafePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if got := nmcliPath(); got != "/usr/bin/nmcli" {
		t.Fatal("missing fallback", got)
	}
	fake := filepath.Join(dir, "nmcli")
	if err := os.WriteFile(fake, []byte("unsafe"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fake, 0777); err != nil {
		t.Fatal(err)
	}
	if got := nmcliPath(); got != "/usr/bin/nmcli" {
		t.Fatal("accepted writable binary", got)
	}
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	if got := nmcliPath(); got != "/usr/bin/nmcli" {
		t.Fatal("accepted relative lookup", got)
	}
}
