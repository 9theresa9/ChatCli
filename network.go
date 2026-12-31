package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/sec"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	ma "github.com/multiformats/go-multiaddr"
)

const maxText = 4096
const hello = "ChatCli/1"
const timeout = 8 * time.Second

type event struct {
	from, text string
	color      int
}
type session struct {
	net.Conn
	id    string
	color int
	out   chan string
}
type node struct {
	*book
	ln     net.Listener
	port   int
	secure *noise.Transport
	lan    bool
	events chan event
	slots  chan struct{}
	done   chan struct{}
	mu     sync.Mutex
	active *session
	guided bool
	permit candidate
}

func allowed(ip net.IP, lan bool) bool {
	return ip.To4() != nil && (ip.IsLoopback() || lan && ip.IsPrivate())
}
func target(addr string, lan bool) (string, peer.ID, error) {
	bad := errors.New("invalid or disabled address")
	a, err := ma.NewMultiaddr(addr)
	if err != nil {
		return "", "", bad
	}
	parts := strings.Split(a.String(), "/")
	if len(parts) != 7 || parts[1] != "ip4" || parts[3] != "tcp" || parts[5] != "p2p" || !allowed(net.ParseIP(parts[2]), lan) || parts[4] == "0" {
		return "", "", bad
	}
	id, err := peer.Decode(parts[6])
	return net.JoinHostPort(parts[2], parts[4]), id, err
}

func (n *node) current() *session { n.mu.Lock(); defer n.mu.Unlock(); return n.active }
func (n *node) stop() {
	close(n.done)
	n.ln.Close()
	if s := n.current(); s != nil {
		s.Close()
	}
}
func (n *node) emit(e event) {
	if n.guided && e.from == "" && !strings.HasPrefix(e.text, "Online ") && !strings.HasPrefix(e.text, "Disconnected ") {
		// Unsolicited handshake failures must not flood the menu.
		return
	}
	select {
	case n.events <- e:
	case <-n.done:
	}
}
func (n *node) accept(ln net.Listener, lan bool) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		n.mu.Lock()
		if ln != n.ln || !allowed(c.RemoteAddr().(*net.TCPAddr).IP, lan) || n.active != nil {
			n.mu.Unlock()
			c.Close()
			continue
		}
		select {
		case n.slots <- struct{}{}:
			go n.run(c, "", "", nil)
		default:
			c.Close()
		}
		n.mu.Unlock()
	}
}
func (n *node) connect(addr string) string {
	endpoint, id, err := target(addr, n.lan)
	if err != nil {
		if !n.lan {
			return "Local only. For Wi-Fi use /lan first. Paste the full /ip4/... address"
		}
		return "Invalid address. Ask for a fresh /addr (private IPv4 only)"
	}
	if !n.approved(id.String()) {
		return "Untrusted. Verify full ID out of band before /trust"
	}
	if n.current() != nil {
		return "Busy. Use /disconnect first"
	}
	select {
	case n.slots <- struct{}{}:
		var local *net.TCPAddr
		if n.lan {
			local = &net.TCPAddr{IP: n.ln.Addr().(*net.TCPAddr).IP}
		}
		go n.run(nil, endpoint, id, local)
		return "Connecting..."
	default:
		return "Busy"
	}
}

func (n *node) run(raw net.Conn, endpoint string, want peer.ID, local *net.TCPAddr) {
	defer func() { <-n.slots }()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var c sec.SecureConn
	var err error
	if raw == nil {
		dialer := net.Dialer{}
		if local != nil {
			dialer.LocalAddr = local
		}
		raw, err = dialer.DialContext(ctx, "tcp4", endpoint)
		if err != nil {
			n.emit(event{text: "Dial failed. Check current /addr, same Wi-Fi and client isolation"})
			return
		}
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(timeout))
	if want != "" {
		c, err = n.secure.SecureOutbound(ctx, raw, want)
	} else {
		c, err = n.secure.SecureInbound(ctx, raw, "")
	}
	if err != nil || want != "" && c.RemotePeer() != want {
		n.emit(event{text: "Noise or identity check failed"})
		return
	}
	id := c.RemotePeer().String()
	p := n.snapshot()
	if !n.approved(id) {
		n.emit(event{text: "Rejected untrusted peer"})
		return
	}
	if writeFrame(c, hello+"/"+strconv.Itoa(p.Color)) != nil {
		return
	}
	msg, err := readFrame(c)
	color, e := strconv.Atoi(strings.TrimPrefix(msg, hello+"/"))
	if err != nil || e != nil || color < 1 || color > 10 || msg != hello+"/"+strconv.Itoa(color) {
		n.emit(event{text: "Peer refused or incompatible. Check both /friends lists and versions"})
		return
	}
	cancel()
	s := &session{c, id, color, make(chan string, 8)}
	if !n.activate(s) {
		return
	}
	defer func() {
		n.mu.Lock()
		n.active = nil
		n.mu.Unlock()
		n.emit(event{text: "Disconnected " + id})
	}()
	n.emit(event{text: fmt.Sprintf("Online %s (color %d)", id, color)})
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		defer c.Close()
		var seq uint64
		for {
			select {
			case <-finished:
				return
			case text := <-s.out:
				seq++
				c.SetWriteDeadline(time.Now().Add(timeout))
				if writeFrame(c, fmt.Sprintf("%d/%s", seq, text)) != nil {
					return
				}
			}
		}
	}()
	var count int
	start := time.Now()
	for seq := uint64(1); ; seq++ {
		c.SetReadDeadline(time.Now().Add(30 * time.Minute))
		msg, err := readFrame(c)
		if err != nil {
			return
		}
		if time.Since(start) >= time.Second {
			start = time.Now()
			count = 0
		}
		count++
		body, ok := decodeMessage(msg, seq)
		if !ok || count > 20 {
			return
		}
		n.emit(event{id, body, color})
	}
}

func writeFrame(w io.Writer, s string) error {
	if len(s) > maxText+21 {
		return errors.New("oversized frame")
	}
	buf := make([]byte, len(s)+2)
	binary.BigEndian.PutUint16(buf, uint16(len(s)))
	copy(buf[2:], s)
	n, err := w.Write(buf)
	if err == nil && n != len(buf) {
		return io.ErrShortWrite
	}
	return err
}
func readFrame(r io.Reader) (string, error) {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return "", err
	}
	size := binary.BigEndian.Uint16(header[:])
	if size == 0 || size > maxText+21 {
		return "", errors.New("bad frame length")
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return string(data), err
}

func decodeMessage(msg string, seq uint64) (string, bool) {
	body, ok := strings.CutPrefix(msg, strconv.FormatUint(seq, 10)+"/")
	return body, ok && printable(body, maxText)
}
