package ui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/9theresa9/ChatCli/internal/trustedexec"
)

func clipboardImage() ([]byte, error) { return linuxClipboard(nil) }

func writeClipboard(text string) error {
	_, err := linuxClipboard([]byte(text))
	return err
}

func linuxClipboard(input []byte) ([]byte, error) {
	env := []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
	var name string
	var args []string
	// Only local Wayland or X11 displays. Never forward screenshots over
	// an SSH X11 proxy, TCP display or an inherited display socket.
	if wayland, dir := os.Getenv("WAYLAND_DISPLAY"), os.Getenv("XDG_RUNTIME_DIR"); wayland != "" && filepath.Base(wayland) == wayland && filepath.IsAbs(dir) {
		env = append(env, "WAYLAND_DISPLAY="+wayland, "XDG_RUNTIME_DIR="+dir)
		if input == nil {
			name, args = "wl-paste", []string{"--no-newline", "--type", "image/png"}
		} else {
			name, args = "wl-copy", []string{"--type", "text/plain;charset=utf-8"}
		}
	} else if display := os.Getenv("DISPLAY"); strings.HasPrefix(display, ":") && !strings.ContainsAny(display[1:], "/:") {
		name = "xclip"
		env = append(env, "DISPLAY="+display, "HOME="+os.Getenv("HOME"))
		if auth := os.Getenv("XAUTHORITY"); filepath.IsAbs(auth) {
			env = append(env, "XAUTHORITY="+auth)
		}
		args = []string{"-selection", "clipboard"}
		if input == nil {
			args = append(args, "-out", "-target", "image/png")
		} else {
			args = append(args, "-in", "-target", "UTF8_STRING")
		}
	} else {
		return nil, errClipboard
	}
	return runClipboard(trustedexec.LookPath(name, "/usr/bin/"+name), args, env, input)
}
