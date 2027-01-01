package desktop

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/9theresa9/ChatCli/internal/ui"
	"github.com/charmbracelet/x/term"
)

func connect(dir string, auto bool) (net.Conn, error) {
	c, err := dial(dir)
	if auto && absent(err) {
		exe, e := os.Executable()
		if e != nil {
			return nil, e
		}
		cmd := exec.Command(exe, "_background")
		cmd.Dir = dir
		if e = spawn(cmd); e != nil {
			return nil, e
		}
		cmd.Process.Release()
		until := time.Now().Add(8 * time.Second)
		for time.Now().Before(until) {
			time.Sleep(60 * time.Millisecond)
			c, err = dial(dir)
			if err == nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if !authorized(c, true) {
		c.Close()
		return nil, errIdentity
	}
	return c, nil
}
func Run(action string, o ui.Options) error {
	if action == "attach" {
		if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
			return errors.New("Interactive mode requires a terminal")
		}
		if e := o.Detect(); e != nil {
			return e
		}
	}
	if !filepath.IsAbs(o.Dir) {
		return errors.New("Use an absolute configuration directory")
	}
	if err := os.MkdirAll(o.Dir, 0700); err != nil {
		return err
	}
	dir, e := filepath.EvalSymlinks(o.Dir)
	if e != nil {
		return e
	}
	if action == "_background" {
		return serve(dir, o.Extensions)
	}
	auto := action == "start" || action == "attach"
	c, e := connect(dir, auto)
	if e != nil {
		if !auto && absent(e) {
			fmt.Println("ChatCli stopped.")
			return nil
		}
		return e
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(30 * time.Second))
	if e = send(c, request{action, o.Plain, o.Still}); e != nil {
		return e
	}
	var reply response
	if e = recv(c, &reply, 1024); e != nil {
		return fmt.Errorf("Cannot confirm ChatCli %s: %w", action, e)
	}
	if action == "attach" {
		if reply.Status != "attached" {
			return errors.New(reply.Status)
		}
		return render(c, o.Plain)
	}
	if action == "stop" && reply.Status != "stopped" {
		return errors.New(reply.Status)
	}
	fmt.Println("ChatCli " + reply.Status + ".")
	if action == "start" {
		fmt.Println("Open chatcli to unlock. Private chat stays active until /lock or chatcli stop.")
	}
	return nil
}
