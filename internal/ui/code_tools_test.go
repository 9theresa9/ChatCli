package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/charmbracelet/x/ansi"
)

func TestCodeBundleFrozenAndBounded(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := put("one file.go", "package main\r\n")
	b := put("two.go", "func main() {}")
	u := &console{plain: true}
	var sent string
	send := func(text string) error { sent = text; return nil }
	command := "/bundle go " + strconv.Quote(a) + " | " + b
	view, ok := u.codeBlock(command, "A", send)
	if !ok || sent != "" || strings.Contains(view, dir) || !strings.Contains(view, "two.go") {
		t.Fatal(view)
	}
	u.codeBlock("/codeconfirm", "B", send)
	if sent != "" || u.pendingCode != nil {
		t.Fatal("scope not bound")
	}
	u.codeBlock(command, "A", send)
	put("two.go", "changed")
	u.codeBlock("/codeconfirm", "A", send)
	_, lang, body, ok := parseCode(sent)
	if !ok || lang != "go" || body != "=== one file.go ===\npackage main\n=== two.go ===\nfunc main() {}" {
		t.Fatal(sent)
	}
	sent = ""
	for _, paths := range []string{a, a + "|" + a, a + "|relative.txt", a + "|" + b + "|x|y|z", a + "|" + put("bad", "\x1b[31m"), a + "|" + put("huge", strings.Repeat("x", 4096)), a + "|" + put("lines", strings.Repeat("a\n", 126))} {
		u.codeBlock("/bundle go "+paths, "A", send)
		if sent != "" || u.pendingCode != nil {
			t.Fatal("unsafe bundle accepted")
		}
	}
}

func TestCodeToolsColorAndAlignment(t *testing.T) {
	source := "[code diff] " + strconv.Quote("@@ -1 +1 @@\n-red\n+green")
	rich := renderCode(source, false)
	for _, token := range []string{"111m@@", "203m-red", "122m+green"} {
		if !strings.Contains(rich, token) {
			t.Fatal(rich)
		}
	}
	if plain := renderCode(source, true); ansi.Strip(rich) != plain || strings.Contains(plain, "\x1b") {
		t.Fatal(plain)
	}
	md := "| Name | Count |\n| --- | ---: |\n| 文件夹 | 8 |\n| x | 100 |"
	lines := codeLines("md", md, true)
	for _, line := range lines {
		if ansi.StringWidth(line) != ansi.StringWidth(lines[0]) {
			t.Fatal(lines)
		}
	}
	if !strings.HasSuffix(lines[2], "    8 |") {
		t.Fatal(lines)
	}
	wire := "[code md] " + strconv.Quote(md)
	if _, _, got, ok := parseCode(wire); !ok || got != md {
		t.Fatal("changed markdown source")
	}
	for _, unsafe := range []string{"\x1b[31mAlice: [code go] \"return\"", `[code go] "\x1b[31m"`, "\u202e\x07"} {
		if _, _, _, ok := parseCode(unsafe); ok || strings.ContainsAny(renderCode(unsafe, true), "\x1b\x07\u202e") {
			t.Fatal("unsafe rendered content")
		}
	}
}

type snippetHistory struct {
	conversation
	entries    []chat.Entry
	kind, body string
	number     int
}

func (h *snippetHistory) Entries(end int) ([]chat.Entry, error) {
	if end < 1 || end > len(h.entries) {
		end = len(h.entries)
	}
	return h.entries[:end], nil
}
func (h *snippetHistory) Change(kind string, n int, body string) error {
	h.kind, h.number, h.body = kind, n, body
	return nil
}

func TestCodeViewCommentsAndSnippets(t *testing.T) {
	wire := "Alice: [code go] " + strconv.Quote(strings.Repeat("func f(){}\n", 8)+"return 9")
	h := &snippetHistory{entries: []chat.Entry{
		{Number: 1, Text: "ordinary", Starred: true},
		{Number: 2, Text: wire, Starred: true},
		{Number: 3, Text: wire, Starred: true, Recalled: true},
		{Number: 4, Text: wire},
	}}
	u := &console{plain: true}
	if folded := renderCode(wire, true); strings.Contains(folded, "return 9") || !strings.Contains(folded, "/codeview") {
		t.Fatal(folded)
	}
	view, _ := u.codeTools(h, "/codeview 2")
	if !strings.Contains(view, "8 | func") || !strings.Contains(view, "/codeview 2 9") || strings.Contains(view, "return 9") {
		t.Fatal(view)
	}
	view, _ = u.codeTools(h, "/codeview 2 9")
	if !strings.Contains(view, "9 | return 9") {
		t.Fatal(view)
	}
	view, _ = u.codeTools(h, "/snippets")
	if view != "#2 [go] func f(){}" {
		t.Fatal(view)
	}
	for _, cmd := range []string{"/comment 2 0 a", "/comment 2 -1 x", "/comment 2 10 oops", "/comment 3 1 recalled", "/comment 1 1 ordinary", "/comment 5 1 missing", "/comment 2 1", "/comment 2 1 bad\x1b[31m"} {
		if _, ok := u.codeTools(h, cmd); !ok || h.kind != "" {
			t.Fatal(cmd)
		}
	}
	if _, ok := u.codeTools(h, "/comment 2 9 check  here"); !ok || h.kind != "thread" || h.number != 2 || h.body != "L9: check  here" {
		t.Fatal(h)
	}
}
