package network

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"
)

// One length-delimited request and response per round. Opposite read/write
// order avoids deadlocks even when both ends have a full page to transmit.
func Round(c net.Conn, first bool, send, receive any) error {
	const limit = 60000
	c.SetDeadline(time.Now().Add(timeout))
	write := func() error {
		b, e := json.Marshal(send)
		if e != nil {
			return e
		}
		if len(b) > limit {
			return errors.New("room frame too large")
		}
		frame := binary.BigEndian.AppendUint16(nil, uint16(len(b)))
		n, e := c.Write(append(frame, b...))
		if e == nil && n != len(b)+2 {
			return io.ErrShortWrite
		}
		return e
	}
	read := func() error {
		var header [2]byte
		if _, e := io.ReadFull(c, header[:]); e != nil {
			return e
		}
		size := binary.BigEndian.Uint16(header[:])
		if size == 0 || size > limit {
			return errors.New("bad room frame")
		}
		data := make([]byte, size)
		if _, e := io.ReadFull(c, data); e != nil {
			return e
		}
		return json.Unmarshal(data, receive)
	}
	if first {
		if e := write(); e != nil {
			return e
		}
		return read()
	}
	if e := read(); e != nil {
		return e
	}
	return write()
}
