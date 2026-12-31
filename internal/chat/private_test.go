package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateVault(t *testing.T) {
	d := t.TempDir()
	cfg := Config{Dir: d, Pass: []byte("private fixture")}
	a, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	b, c := testNode(t), testNode(t)
	for _, x := range []*Client{b, c} {
		if e = a.saveDirect(x.Self(), directMessage{ID: x.Self(), Text: "private-secret-" + x.Self()}, false); e != nil {
			t.Fatal(e)
		}
	}
	a.Close()
	if n, e := Open(Config{Dir: d, Pass: []byte("wrong secret")}); e == nil {
		n.Close()
		t.Fatal("bad pass")
	}
	cfg.Pass = []byte("private fixture")
	a, e = Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	for _, x := range []*Client{b, c} {
		rows, e := a.directHistory(x.Self(), 0, 50)
		if e != nil || len(rows) != 1 || rows[0].Text != "private-secret-"+x.Self() {
			t.Fatal("isolation", e)
		}
	}
	filepath.WalkDir(d, func(p string, f os.DirEntry, e error) error {
		if e != nil {
			t.Fatal(e)
		}
		if !f.IsDir() {
			v, _ := os.ReadFile(p)
			if bytes.Contains(v, []byte("private-secret-")) {
				t.Fatal("plaintext")
			}
		}
		return nil
	})
}
