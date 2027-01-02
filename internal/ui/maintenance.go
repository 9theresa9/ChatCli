package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"unicode/utf8"

	"github.com/9theresa9/ChatCli/internal/chat"
	"github.com/9theresa9/ChatCli/internal/history"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/charmbracelet/x/term"
)

// Keep passphrases out of shell arguments and command history. The caller
// owns the returned buffer and clears it after the operation.
func readPassphrase(prompt string) ([]byte, error) {
	fd := os.Stdin.Fd()
	if !term.IsTerminal(fd) {
		return nil, errors.New("Passphrase input requires an interactive terminal")
	}
	fmt.Fprint(os.Stderr, prompt)
	pass, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil || utf8.RuneCount(pass) < 8 || !textsafe.Printable(string(pass), 512) {
		clear(pass)
		return nil, errors.New("Use at least eight printable characters and at most 512 bytes")
	}
	return pass, nil
}
func confirmPassphrase(prompt string) ([]byte, error) {
	pass, err := readPassphrase(prompt)
	if err != nil {
		return nil, err
	}
	repeat, err := readPassphrase("Repeat passphrase: ")
	defer clear(repeat)
	if err != nil || !bytes.Equal(pass, repeat) {
		clear(pass)
		return nil, errors.New("Passphrases differ or could not be read")
	}
	return pass, nil
}

// Maintenance runs locally before the background process can start or attach.
func Maintenance(dir string, args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	var err error
	switch args[0] {
	case "backup", "restore":
		if len(args) != 2 || args[1] == "" {
			return true, errors.New("Usage: chatcli [-dir DIR] backup FILE | restore FILE")
		}
		var pass []byte
		if args[0] == "backup" {
			pass, err = confirmPassphrase("New backup passphrase: ")
			defer clear(pass)
			if err == nil {
				err = history.Backup(dir, args[1], pass)
			}
		} else {
			pass, err = readPassphrase("Backup passphrase: ")
			defer clear(pass)
			if err == nil {
				err = history.Restore(dir, args[1], pass)
			}
		}
	case "usage":
		if len(args) != 1 {
			return true, errors.New("Usage: chatcli [-dir DIR] usage")
		}
		usage, err := history.StorageUsage(dir)
		if err != nil {
			return true, err
		}
		fmt.Printf("Archive bytes: databases %d, chat %d, files %d, pictures %d, rollback %d\n",
			usage.Databases, usage.Chat, usage.Files, usage.Pictures, usage.Rollback)
		return true, nil
	case "check", "passwd", "compact":
		slot := 0
		if len(args) != 1 {
			if len(args) == 3 && args[1] == "room" {
				slot, _ = strconv.Atoi(args[2])
			}
			if slot < 1 || slot > chat.MaxRoomSlot {
				return true, errors.New("Usage: chatcli [-dir DIR] check|passwd|compact [room 1-99]")
			}
		}
		pass, errRead := readPassphrase("Current archive passphrase: ")
		if errRead != nil {
			return true, errRead
		}
		defer clear(pass)
		if args[0] == "compact" {
			err = history.Compact(dir, slot, pass)
			break
		}
		var replacement []byte
		if args[0] == "passwd" {
			replacement, err = confirmPassphrase("New archive passphrase: ")
			if err != nil {
				return true, err
			}
			defer clear(replacement)
		}
		err = chat.Maintain(dir, slot, pass, replacement)
	default:
		return false, nil
	}
	if err == nil {
		fmt.Println(args[0], "complete")
	}
	return true, err
}
