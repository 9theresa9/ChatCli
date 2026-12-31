package main

import (
	"flag"
	"fmt"
	"github.com/9theresa9/ChatCli/internal/ui"
	"os"
	"path/filepath"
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
	flag.Parse()
	return ui.Run(ui.Options{Dir: *dir, LAN: *lan, Port: *port, Plain: *plain, Color: *color, Still: *still, Line: *line, Advanced: *advanced})
}
