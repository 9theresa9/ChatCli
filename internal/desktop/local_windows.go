package desktop

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func pipe(dir string) (string, string, error) {
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return "", "", e
	}
	sid := user.User.Sid.String()
	return fmt.Sprintf(`\\.\pipe\ChatCli-%x`, sha256.Sum256([]byte(sid+"/"+strings.ToLower(dir)))), sid, nil
}
func listen(dir string) (net.Listener, error) {
	name, sid, e := pipe(dir)
	if e != nil {
		return nil, e
	}
	// go-winio creates the first instance exclusively and rejects remote clients.
	return winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;" + sid + ")", InputBufferSize: 65536, OutputBufferSize: 65536})
}
func dial(dir string) (net.Conn, error) {
	name, _, e := pipe(dir)
	if e != nil {
		return nil, e
	}
	wait := time.Second
	return winio.DialPipe(name, &wait)
}
func authorized(c net.Conn, server bool) bool {
	// Incoming clients have already passed the protected current-user DACL.
	if !server {
		return true
	}
	f, ok := c.(interface{ Fd() uintptr })
	var pid uint32
	if !ok || windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &pid) != nil {
		return false
	}
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(proc)
	var token windows.Token
	if windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, e := token.GetTokenUser()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil || err != nil || !user.User.Sid.Equals(me.User.Sid) {
		return false
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	return windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) == nil && sameBinary(windows.UTF16ToString(buf[:n]))
}
func spawn(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := c.Start(); err != nil {
		// Some job policies disallow breakaway. Respect the enclosing job.
		fallback := exec.Command(c.Path, c.Args[1:]...)
		fallback.Dir = c.Dir
		fallback.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
		if err = fallback.Start(); err != nil {
			return err
		}
		c.Process = fallback.Process
	}
	return nil
}
func absent(e error) bool { return errors.Is(e, windows.ERROR_FILE_NOT_FOUND) }
