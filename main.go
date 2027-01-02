package main

import (
	"flag"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/extension"
	"os"
	"path/filepath"

	"github.com/9theresa9/ChatCli/internal/desktop"
	"github.com/9theresa9/ChatCli/internal/ui"
)

func main() {
	if err := start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func start() error {
	base, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("no config directory")
	}
	dir := flag.String("dir", filepath.Join(base, "ChatCli"), "private device directory")
	lan := flag.String("lan", "", "bind this private IPv4 and enable LAN")
	port := flag.Int("port", 0, "TCP port (default random)")
	plain := flag.Bool("plain", false, "ASCII without color")
	still := flag.Bool("still", false, "disable blinking")
	line := flag.Bool("line", false, "simple streaming console")
	advanced := flag.Bool("advanced", false, "open manual command console")
	color := flag.String("color", "auto", "auto, always, never")
	foreground := flag.Bool("foreground", false, "run without background process")
	flag.Parse()
	o := ui.Options{Dir: *dir, LAN: *lan, Port: *port, Plain: *plain, Color: *color, Still: *still, Line: *line, Advanced: *advanced}
	o.Extensions = &extension.Registry{}
	if err := ui.RegisterBot(o.Extensions); err != nil {
		return err
	}
	legacy := *foreground || *line || *advanced || *lan != "" || *port != 0
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "dir" {
			legacy = true
		}
	})
	if handled, err := ui.Maintenance(*dir, flag.Args()); handled {
		return err
	}
	if flag.Arg(0) == "send" {
		return ui.QueueFile(o.Dir, flag.Args()[1:])
	}
	if legacy && flag.NArg() == 0 {
		return ui.Run(o)
	}
	action := "attach"
	if flag.NArg() > 0 {
		action = flag.Arg(0)
		if legacy || flag.NArg() != 1 || (action != "start" && action != "stop" && action != "status" && action != "_background") {
			return fmt.Errorf("Usage: chatcli [start|status|stop]")
		}
	}
	return desktop.Run(action, o)
}
