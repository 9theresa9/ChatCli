package network

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/textsafe"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/sec"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	ma "github.com/multiformats/go-multiaddr"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const MaxText = 4096
const hello = "ChatCli/1"
const timeout = 8 * time.Second

func Allowed(ip net.IP, lan bool) bool {
	return ip.To4() != nil && (ip.IsLoopback() || lan && ip.IsPrivate())
}

func Target(addr string, lan bool) (string, peer.ID, error) {
	bad := errors.New("invalid or disabled address")
	a, err := ma.NewMultiaddr(addr)
	if err != nil {
		return "", "", bad
	}
	parts := strings.Split(a.String(), "/")
	if len(parts) != 7 || parts[1] != "ip4" || parts[3] != "tcp" || parts[5] != "p2p" || !Allowed(net.ParseIP(parts[2]), lan) || parts[4] == "0" {
		return "", "", bad
	}
	id, err := peer.Decode(parts[6])
	return net.JoinHostPort(parts[2], parts[4]), id, err
}

func Listen(ip string, port int) (net.Listener, error) {
	if ip != "127.0.0.1" && !Private4(net.ParseIP(ip)) {
		return nil, errors.New("invalid bind IP")
	}
	return net.Listen("tcp4", fmt.Sprintf("%s:%d", ip, port))
}

type Transport struct{ secure *noise.Transport }

func New(key crypto.PrivKey) (*Transport, error) {
	t, err := noise.New(noise.ID, key, nil)
	if err != nil {
		return nil, err
	}
	return &Transport{t}, nil
}

// Authenticate returns a Noise-authenticated identity. The application must
// approve it before calling Exchange or Pump.
func (t *Transport) Authenticate(raw net.Conn, endpoint string, want peer.ID, local *net.TCPAddr) (net.Conn, string, error) {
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
			return nil, "", errors.New("Dial failed. Check current /addr, same Wi-Fi and client isolation")
		}
	}

	raw.SetDeadline(time.Now().Add(timeout))
	if want != "" {
		c, err = t.secure.SecureOutbound(ctx, raw, want)
	} else {
		c, err = t.secure.SecureInbound(ctx, raw, "")
	}
	if err != nil || want != "" && c.RemotePeer() != want {
		raw.Close()
		return nil, "", errors.New("Noise or identity check failed")
	}

	return c, c.RemotePeer().String(), nil
}

func Exchange(c net.Conn, ownColor int) (int, error) {
	if err := writeFrame(c, hello+"/"+strconv.Itoa(ownColor)); err != nil {
		return 0, err
	}
	msg, err := readFrame(c)
	color, e := strconv.Atoi(strings.TrimPrefix(msg, hello+"/"))
	if err != nil || e != nil || color < 1 || color > 10 || msg != hello+"/"+strconv.Itoa(color) {

		return 0, errors.New("invalid hello")
	}
	return color, nil
}

func Pump(c net.Conn, out <-chan string, receive func(string)) {
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		defer c.Close()
		var seq uint64
		for {
			select {
			case <-finished:
				return
			case text := <-out:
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
		receive(body)
	}
}

func writeFrame(w io.Writer, s string) error {
	if len(s) > MaxText+21 {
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
	if size == 0 || size > MaxText+21 {
		return "", errors.New("bad frame length")
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return string(data), err
}

func decodeMessage(msg string, seq uint64) (string, bool) {
	body, ok := strings.CutPrefix(msg, strconv.FormatUint(seq, 10)+"/")
	return body, ok && textsafe.Printable(body, MaxText)
}
