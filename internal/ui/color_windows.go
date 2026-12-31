package ui

import "golang.org/x/sys/windows"

// Probe the actual output handle. Bubble Tea owns console modes while running.
func supportsVT(fd uintptr) bool {
	h := windows.Handle(fd)
	var old uint32
	if windows.GetConsoleMode(h, &old) != nil {
		return false
	}
	if old&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	if windows.SetConsoleMode(h, old|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return false
	}
	return windows.SetConsoleMode(h, old) == nil
}
