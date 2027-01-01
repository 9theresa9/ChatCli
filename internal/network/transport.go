package network

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/transfer"
	"github.com/libp2p/go-libp2p/p2p/net/upgrader"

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
	"sync"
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

func New(key crypto.PrivKey) (*Transport, error)        { return newTransport(key, false) }
func NewMailbox(key crypto.PrivKey) (*Transport, error) { return newTransport(key, true) }
func newTransport(key crypto.PrivKey, mail bool) (*Transport, error) {
	mux := []upgrader.StreamMuxer{{ID: fileMux}}
	if mail {
		mux = []upgrader.StreamMuxer{{ID: mailMux}, {ID: fileMux}}
	}
	t, err := noise.New(noise.ID, key, mux)
	if err != nil {
		return nil, err
	}
	return &Transport{t}, nil
}

// Bind the socket itself to the owner, including the gap between Noise
// authentication and session registration. Stop the hook on normal close.
type ownedConn struct {
	net.Conn
	stop        func() bool
	closeSocket func() error
}

func (c *ownedConn) Close() error {
	c.stop()
	return c.closeSocket()
}

// Authenticate returns a Noise-authenticated identity. The application must
// approve it before calling Exchange or Pump.
func (t *Transport) Authenticate(parent context.Context, raw net.Conn, endpoint string, want peer.ID, local *net.TCPAddr) (net.Conn, string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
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

	closeSocket := sync.OnceValue(raw.Close)
	raw = &ownedConn{Conn: raw, closeSocket: closeSocket, stop: context.AfterFunc(parent, func() { closeSocket() })}
	if err := raw.SetDeadline(time.Now().Add(timeout)); err != nil {
		raw.Close()
		return nil, "", err
	}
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
	// Noise clears its handshake deadline before handing the stream back.
	if err := c.SetDeadline(time.Now().Add(timeout)); err != nil {
		return 0, err
	}
	if err := writeFrame(c, hello+"/"+strconv.Itoa(ownColor)); err != nil {
		return 0, err
	}
	msg, err := readFrame(c)
	color, e := strconv.Atoi(strings.TrimPrefix(msg, hello+"/"))
	if err != nil || e != nil || color < 1 || color > 10 || msg != hello+"/"+strconv.Itoa(color) {

		return 0, errors.New("invalid hello")
	}
	return color, c.SetDeadline(time.Time{})
}

// Noise negotiates our text/file multiplexing capability. A legacy peer
// with no common extension continues using only the original text frames.
const mailMux = "/chatcli/mail/1"

func SupportsMail(c net.Conn) bool {
	s, ok := c.(sec.SecureConn)
	return ok && s.ConnState().StreamMultiplexer == mailMux
}

const fileMux = "/chatcli/text-file/1"

func SupportsFiles(c net.Conn) bool {
	s, ok := c.(sec.SecureConn)
	return ok && (s.ConnState().StreamMultiplexer == fileMux || SupportsMail(c))
}
func Pump(c net.Conn, out <-chan string, receive func(string), files *transfer.Link) {
	finished := make(chan struct{})
	writerDone := make(chan struct{})
	defer func() {
		close(finished)
		c.Close()
		<-writerDone
	}()
	go func() {
		defer close(writerDone)
		defer c.Close()
		var seq uint64
		var ticks <-chan time.Time
		if files != nil {
			t := time.NewTicker(15 * time.Millisecond)
			defer t.Stop()
			ticks = t.C
		}
		for {
			var body string
			select {
			case <-finished:
				return
			case text := <-out:
				body = "/" + text
			case <-ticks:
				p := files.Next()
				if p == nil {
					continue
				}
				data, err := json.Marshal(p)
				if err != nil {
					return
				}
				body = ":" + string(data)
			}
			seq++
			c.SetWriteDeadline(time.Now().Add(timeout))
			if writeLimited(c, strconv.FormatUint(seq, 10)+body, wireLimit) != nil {
				return
			}
		}
	}()
	var count, fileCount int
	start := time.Now()
	for seq := uint64(1); ; seq++ {
		c.SetReadDeadline(time.Now().Add(30 * time.Minute))
		msg, err := readLimited(c, wireLimit)
		if err != nil {
			return
		}
		if time.Since(start) >= time.Second {
			start = time.Now()
			count = 0
			fileCount = 0
		}
		if body, ok := strings.CutPrefix(msg, strconv.FormatUint(seq, 10)+":"); ok {
			fileCount++
			var p transfer.Packet
			if files == nil || fileCount > 100 || json.Unmarshal([]byte(body), &p) != nil {
				return
			}
			files.Receive(&p)
			continue
		}
		count++
		body, ok := decodeMessage(msg, seq)
		if !ok || count > 20 {
			return
		}
		receive(body)
	}
}

const wireLimit = 18 << 10

func writeFrame(w io.Writer, s string) error { return writeLimited(w, s, MaxText+21) }
func writeLimited(w io.Writer, s string, limit int) error {
	if len(s) > limit {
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

func readFrame(r io.Reader) (string, error) { return readLimited(r, MaxText+21) }
func readLimited(r io.Reader, limit int) (string, error) {
	var header [2]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return "", err
	}
	size := binary.BigEndian.Uint16(header[:])
	if size == 0 || int(size) > limit {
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
