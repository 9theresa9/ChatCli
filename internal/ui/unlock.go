package ui

import (
	"bytes"
	"fmt"
	"github.com/charmbracelet/x/term"
	"os"
	"path/filepath"
)

// Terminal input is read without echo. In -line pipe mode consume exactly
// one record at a time so no buffered input leaks into the chat editor.
func privatePass(dir string, line bool) ([]byte, error) {
	tty := term.IsTerminal(os.Stdin.Fd())
	if !tty && !line {
		return nil, fmt.Errorf("Private history requires a terminal")
	}
	read := func(label string) ([]byte, error) {
		fmt.Println(label)
		if tty {
			b, e := term.ReadPassword(os.Stdin.Fd())
			fmt.Println()
			return b, e
		}
		var b []byte
		for len(b) <= 512 {
			var ch [1]byte
			if _, e := os.Stdin.Read(ch[:]); e != nil {
				clear(b)
				return nil, e
			}
			if ch[0] == '\n' {
				return bytes.TrimSuffix(b, []byte{'\r'}), nil
			}
			b = append(b, ch[0])
		}
		clear(b)
		return nil, fmt.Errorf("Passphrase too long")
	}
	_, e := os.Lstat(filepath.Join(dir, "private.db"))
	fresh := os.IsNotExist(e)
	label := "Unlock private history. Enter passphrase:"
	if fresh {
		label = "Set private history passphrase (8+ characters). Lost passwords cannot be recovered:"
	}
	b, e := read(label)
	if e != nil {
		clear(b)
		return nil, e
	}
	if fresh {
		other, e := read("Repeat private passphrase:")
		defer clear(other)
		if e != nil || !bytes.Equal(b, other) {
			clear(b)
			return nil, fmt.Errorf("Passphrases differ")
		}
	}
	return b, nil
}
