package trustedexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// LookPath rejects relative entries and files replaceable by non-root
// users. Apply the same checks to the system fallback.
func LookPath(name, fallback string) string {
	if path, err := exec.LookPath(name); err == nil {
		if resolved := trusted(name, path); resolved != "" {
			return resolved
		}
	}
	return trusted(name, fallback)
}

func trusted(name, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Base(path) != name {
		return ""
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return ""
		}
		if p == path && (!info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0) || p != path && !info.IsDir() {
			return ""
		}
		if p == "/" {
			return path
		}
	}
}
