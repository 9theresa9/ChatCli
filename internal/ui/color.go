package ui

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"os"
)

func useColor(tty, vt, noColor, plain bool, mode string) bool {
	if plain || mode == "never" {
		return false
	}
	return mode == "always" || tty && vt && !noColor
}
func (o *Options) detect() error {
	switch o.Color {
	case "", "auto", "always", "never":
	default:
		return fmt.Errorf("-color must be auto, always or never")
	}
	fd := os.Stdout.Fd()
	tty := term.IsTerminal(fd)
	o.Plain = !useColor(tty, tty && supportsVT(fd), os.Getenv("NO_COLOR") != "", o.Plain || o.Line, o.Color)
	return nil
}
func colors(plain bool) tea.ProgramOption {
	if plain {
		return tea.WithColorProfile(colorprofile.ASCII)
	}
	return tea.WithColorProfile(colorprofile.ANSI256)
}
