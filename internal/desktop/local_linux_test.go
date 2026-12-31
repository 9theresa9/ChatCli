package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEndpointIsolation(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0755)
	if l, e := listen(dir); e == nil {
		l.Close()
		t.Fatal("public dir")
	}
	os.Chmod(dir, 0700)
	path := filepath.Join(dir, "desktop.fifo")
	file := filepath.Join(dir, "ordinary")
	if e := os.WriteFile(file, []byte("unchanged"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(file, path); e != nil {
		t.Fatal(e)
	}
	if l, e := listen(dir); e == nil {
		l.Close()
		t.Fatal("symlink")
	}
	if _, e := dial(dir); e == nil {
		t.Fatal("unsafe endpoint")
	}
	if b, e := os.ReadFile(file); e != nil || string(b) != "unchanged" {
		t.Fatal("modified")
	}
}
