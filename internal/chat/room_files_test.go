package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/9theresa9/ChatCli/internal/network"
)

// Exercise the same signed roster, negotiated file channel and encrypted
// reopen used by the room UI. Neither station is online at confirmation.
func TestRoomFileCatchUpAfterBothRestart(t *testing.T) {
	local := network.IsolatedLoopback()
	a, b := node(t, local), node(t, local)
	checkRoom(t, a.Create("files"))
	invite(t, a, b)
	b.stop()
	a.stop()
	offline, err := OpenRoom(a.dir, []byte("test password"), false, 0)
	checkRoom(t, err)
	defer offline.Close()
	path := filepath.Join(t.TempDir(), "notes.txt")
	checkRoom(t, os.WriteFile(path, []byte("signed roster"), 0600))
	read, err := offline.Files.Prepare(path)
	checkRoom(t, err)
	read()
	checkRoom(t, offline.Files.ConfirmAll())
	checkRoom(t, offline.Close())
	checkRoom(t, os.Remove(path))
	a.start()
	b.start()
	eventuallyRoom(t, b.Files.Incoming)
	if !strings.Contains(b.Files.Catalog("/files", "", true), "No files") {
		t.Fatal("received before acceptance")
	}
	b.Files.Answer(1, true)
	eventuallyRoom(t, func() bool {
		return strings.Contains(a.Files.Queue(), "No queued") && strings.Contains(b.Files.Catalog("/files", "", true), "notes.txt")
	})
}
