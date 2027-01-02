package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/9theresa9/ChatCli/internal/transfer"
)

func TestCodeBlockPreviewBindsSnapshotAndConversation(t *testing.T) {
	u := &console{plain: true}
	path := filepath.Join(t.TempDir(), "example.go")
	const body = "func hello() {\n\treturn\n}\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	var sent string
	send := func(s string) error { sent = s; return nil }
	for _, action := range []struct{ command, scope string }{{"/codecancel", "A"}, {"/codeconfirm", "B"}, {"/codeconfirm", "A"}} {
		view, ok := u.codeBlock("/codefile go "+path, "A", send)
		if !ok || !strings.Contains(view, "|     return") || sent != "" {
			t.Fatal(view, sent)
		}
		if action.scope == "A" && action.command == "/codeconfirm" {
			if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		u.codeBlock(action.command, action.scope, send)
		if u.pendingCode != nil {
			t.Fatal("draft retained")
		}
	}
	prefix, lang, got, ok := parseCode("Alice: " + sent)
	if !ok || prefix != "Alice: " || lang != "go" || got != body || !strings.Contains(renderCode(sent, false), "\x1b[") {
		t.Fatal(sent)
	}
}

func TestCodeBlockRejectsControlsAndOversize(t *testing.T) {
	u := &console{}
	var sent string
	send := func(s string) error { sent = s; return nil }
	for _, line := range []string{"/code go \x1b[0m", "/code go " + strings.Repeat("x", 4096), "/codefile go relative.go", "/codefile bad] /invalid", "/codeconfirm"} {
		if _, ok := u.codeBlock(line, "A", send); !ok || sent != "" {
			t.Fatal(line)
		}
	}
	for _, literal := range []string{`[code go] "\x1b[31m"`, `[code go] "\u202e"`, `[code go] "x" tail`, "[code "} {
		if _, _, _, ok := parseCode(literal); ok {
			t.Fatal(literal)
		}
	}
	u.codeBlock("/code js let i = 1", "A", send)
	if renderCode(sent, true) != "[js]\n| let i = 1" {
		t.Fatal(sent)
	}
}

func TestFileRecipientUsesUniqueAliasOrFullID(t *testing.T) {
	contacts := map[string]identity.Contact{"first": {Alias: "shared"}, "second": {Alias: "shared"}, "third": {Alias: "unique"}}
	for name, want := range map[string]string{"first": "first", "shared": "", "unique": "third", "thi": "", "": ""} {
		if got := fileRecipient(contacts, name); got != want {
			t.Fatal(name, got)
		}
	}
}

func TestClipboardOutputBound(t *testing.T) {
	var b imageBuffer
	if _, err := b.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write(make([]byte, transfer.Limit)); err == nil || b.data.Len() != 1 {
		t.Fatal("clipboard size guard failed")
	}
}
