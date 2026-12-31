package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The rendezvous FIFO carries only atomic 16-byte random names. The kernel
// holds the singleton lock until exit. No keystrokes or frames enter a file.
type localListener struct {
	dir     string
	control *os.File
}
type pipe struct{ r, w *os.File }
type localAddr string

func (a localAddr) Network() string                { return "fifo" }
func (a localAddr) String() string                 { return string(a) }
func (p *pipe) LocalAddr() net.Addr                { return localAddr("user") }
func (p *pipe) RemoteAddr() net.Addr               { return localAddr("user") }
func (p *pipe) Close() error                       { return errors.Join(p.r.Close(), p.w.Close()) }
func (p *pipe) Read(b []byte) (int, error)         { return p.r.Read(b) }
func (p *pipe) Write(b []byte) (int, error)        { return p.w.Write(b) }
func (p *pipe) SetReadDeadline(t time.Time) error  { return p.r.SetReadDeadline(t) }
func (p *pipe) SetWriteDeadline(t time.Time) error { return p.w.SetWriteDeadline(t) }
func (p *pipe) SetDeadline(t time.Time) error {
	return errors.Join(p.SetReadDeadline(t), p.SetWriteDeadline(t))
}
func (l *localListener) Addr() net.Addr { return localAddr(l.dir) }
func (l *localListener) Close() error   { return l.control.Close() }

func checkDir(dir string) error {
	st, e := os.Stat(dir)
	if e != nil {
		return e
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("ChatCli requires a private user-owned directory (0700)")
	}
	return nil
}
func fifo(path string, mode int) (*os.File, error) {
	fd, e := unix.Open(path, mode|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	var s unix.Stat_t
	if unix.Fstat(fd, &s) != nil || s.Mode&unix.S_IFMT != unix.S_IFIFO || s.Mode&0077 != 0 || s.Uid != uint32(os.Geteuid()) {
		unix.Close(fd)
		return nil, errIdentity
	}
	return os.NewFile(uintptr(fd), path), nil
}
func listen(dir string) (net.Listener, error) {
	if e := checkDir(dir); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "desktop.fifo")
	if e := unix.Mkfifo(path, 0600); e != nil && e != unix.EEXIST {
		return nil, e
	}
	f, e := fifo(path, unix.O_RDWR)
	if e != nil {
		return nil, e
	}
	if e = unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}); e != nil {
		f.Close()
		return nil, e
	}
	return &localListener{dir, f}, nil
}
func (l *localListener) Accept() (net.Conn, error) {
	for {
		var id [16]byte
		if _, e := io.ReadFull(l.control, id[:]); e != nil {
			return nil, e
		}
		base := filepath.Join(l.dir, "attach-"+hex.EncodeToString(id[:]))
		r, e := fifo(base+".in", unix.O_RDONLY)
		if e != nil {
			continue
		}
		w, e := fifo(base+".out", unix.O_WRONLY)
		if e != nil {
			r.Close()
			continue
		}
		if _, e = w.Write([]byte{1}); e != nil {
			r.Close()
			w.Close()
			continue
		}
		return &pipe{r, w}, nil
	}
}
func dial(dir string) (net.Conn, error) {
	if e := checkDir(dir); e != nil {
		return nil, e
	}
	f, e := fifo(filepath.Join(dir, "desktop.fifo"), unix.O_WRONLY)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	lock := unix.Flock_t{Type: unix.F_WRLCK}
	if unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock) != nil || lock.Type != unix.F_WRLCK || lock.Pid <= 0 {
		return nil, unix.ENXIO
	}
	if !sameBinary(fmt.Sprintf("/proc/%d/exe", lock.Pid)) {
		return nil, errIdentity
	}
	var id [16]byte
	rand.Read(id[:])
	base := filepath.Join(dir, "attach-"+hex.EncodeToString(id[:]))
	for _, name := range []string{base + ".in", base + ".out"} {
		if e := unix.Mkfifo(name, 0600); e != nil {
			return nil, e
		}
		defer os.Remove(name)
	}
	// Hold both ends until the server opens its pair, then let EOF signal detach.
	keepIn, e := fifo(base+".in", unix.O_RDONLY)
	if e != nil {
		return nil, e
	}
	defer keepIn.Close()
	w, e := fifo(base+".in", unix.O_WRONLY)
	if e != nil {
		return nil, e
	}
	r, e := fifo(base+".out", unix.O_RDONLY)
	if e != nil {
		w.Close()
		return nil, e
	}
	p := &pipe{r, w}
	keepOut, e := fifo(base+".out", unix.O_WRONLY)
	if e != nil {
		p.Close()
		return nil, e
	}
	defer keepOut.Close()
	until := time.Now().Add(2 * time.Second)
	f.SetWriteDeadline(until)
	r.SetReadDeadline(until)
	var ack [1]byte
	if _, e = f.Write(id[:]); e == nil {
		_, e = io.ReadFull(r, ack[:])
	}
	if e != nil || ack[0] != 1 {
		p.Close()
		return nil, errIdentity
	}
	r.SetReadDeadline(time.Time{})
	return p, nil
}
func authorized(c net.Conn, server bool) bool { _, ok := c.(*pipe); return ok }
func spawn(c *exec.Cmd) error                 { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}; return c.Start() }
func absent(e error) bool                     { return errors.Is(e, unix.ENXIO) || errors.Is(e, unix.ENOENT) }
