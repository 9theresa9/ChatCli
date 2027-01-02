// Package desktop owns the user-local process and its single attached terminal.
// Only typed input events and rendered screens cross this connection.
package desktop

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
)

const maxFrame = 4 << 20

type request struct {
	Action       string
	Plain, Still bool
}
type input struct {
	Blurred *bool `json:",omitempty"`
	Key     *tea.KeyPressMsg
	Paste   *tea.PasteMsg
	Size    *tea.WindowSizeMsg
}
type response struct {
	Bell   bool `json:",omitempty"`
	Status string
	Screen string
	Cursor *tea.Cursor
}

func sameBinary(path string) bool {
	exe, e := os.Executable()
	if e != nil {
		return false
	}
	a, e := os.Stat(exe)
	b, err := os.Stat(path)
	return e == nil && err == nil && os.SameFile(a, b)
}
func send(c net.Conn, v any) error {
	b, e := json.Marshal(v)
	if e != nil || len(b) > maxFrame {
		return errors.New("Invalid local frame")
	}
	defer clear(b)
	c.SetWriteDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Write(binary.BigEndian.AppendUint32(nil, uint32(len(b)))); e != nil {
		return e
	}
	_, e = c.Write(b)
	return e
}
func recv(c net.Conn, v any, limit uint32) error {
	var size [4]byte
	if _, e := io.ReadFull(c, size[:]); e != nil {
		return e
	}
	n := binary.BigEndian.Uint32(size[:])
	if n == 0 || n > limit {
		return errors.New("Invalid local message length")
	}
	b := make([]byte, n)
	defer clear(b)
	if _, e := io.ReadFull(c, b); e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
