package ui

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/identity"
	"github.com/charmbracelet/x/term"
)

// QueueFile is a short foreground session. It never attaches to an already
// unlocked client, changes its selection or starts network discovery.
func QueueFile(dir string, args []string) (err error) {
	if len(args) != 2 || args[0] == "" || !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return errors.New("Use chatcli send <full-device-ID|local-alias> <path> in a terminal")
	}
	if st, err := os.Lstat(filepath.Join(dir, "private.db")); err != nil || !st.Mode().IsRegular() {
		return errors.New("Unlock private chat and pair a device first")
	}
	pass, err := readPassphrase("Private chat passphrase: ")
	if err != nil {
		return err
	}
	c, err := chat.Open(chat.Config{Dir: dir, Pass: pass})
	clear(pass)
	if err != nil {
		return errors.New("Could not unlock private chat. If already running, use /send inside ChatCli.")
	}
	defer func() { err = errors.Join(err, c.Shutdown()) }()
	id := fileRecipient(c.Snapshot().Friends, args[0])
	if id == "" || !c.SelectPeer(id) {
		return errors.New("Use one verified contact's full device ID or unique local alias")
	}
	h := c.Transfers()
	read, err := h.Prepare(args[1])
	if err != nil {
		return err
	}
	read()
	if !h.Previewing() {
		return errors.New(h.Status())
	}
	fmt.Printf("Recipient %s\n%s\nType /confirm to queue this snapshot: ", id, h.Status())

	line, err := bufio.NewReaderSize(os.Stdin, 16).ReadSlice('\n')
	if err != nil || strings.TrimSpace(string(line)) != "/confirm" {
		h.CancelPreview()
		return errors.New("File cancelled")
	}
	if err := h.Confirm(); err != nil {
		return err
	}
	fmt.Println("Queued locally. Unlock ChatCli on Wi-Fi for delivery.")
	return nil
}

// Only a local alias may abbreviate a full ID. Never resolve remote display
// names or a contact index that might change while typing.
func fileRecipient(friends map[string]identity.Contact, target string) string {
	if _, ok := friends[target]; ok {
		return target
	}
	var selected string
	for id, f := range friends {
		if f.Alias == target && target != "" {
			if selected != "" {
				return ""
			}
			selected = id
		}
	}
	return selected
}
