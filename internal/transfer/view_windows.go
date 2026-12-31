package transfer

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"path/filepath"
)

// Never dispatch through associations, shell, PATH or the download folder.
func showImage(path string) bool {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	cmd := exec.Command(filepath.Join(sys, "mspaint.exe"), abs)
	cmd.Dir = sys
	if cmd.Start() != nil {
		return false
	}
	go cmd.Wait()
	return true
}
