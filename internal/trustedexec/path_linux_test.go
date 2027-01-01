package trustedexec

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNmcliLookupRejectsUnsafePath(t *testing.T) {
	dir := t.TempDir()
	fallback := filepath.Join(t.TempDir(), "nmcli")
	t.Setenv("PATH", dir)
	if got := LookPath("nmcli", fallback); got != "" {
		t.Fatal("accepted missing executable", got)
	}
	fake := filepath.Join(dir, "nmcli")
	if err := os.WriteFile(fake, []byte("unsafe"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fake, 0777); err != nil {
		t.Fatal(err)
	}
	if got := LookPath("nmcli", fallback); got != "" {
		t.Fatal("accepted writable binary", got)
	}
	if err := os.Symlink(fake, fallback); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if got := LookPath("nmcli", fallback); got != "" {
		t.Fatal("accepted fallback pointing to writable binary", got)
	}
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	if got := LookPath("nmcli", fallback); got != "" {
		t.Fatal("accepted relative lookup", got)
	}
}
