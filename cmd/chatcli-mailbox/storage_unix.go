//go:build unix

package main

import (
	"os"
	"syscall"
)

// Check ownership as well as mode, even when launched with elevated privileges.
func privateStorage(st os.FileInfo) bool {
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return false
	}
	if st.IsDir() {
		return st.Mode().Perm() == 0700
	}
	return stat.Nlink == 1 && st.Mode().Perm() == 0600
}
