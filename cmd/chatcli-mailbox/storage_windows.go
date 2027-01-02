package main

import (
	"os"
	"syscall"
)

// Access is controlled by the service account's ACLs on Windows.
func privateStorage(st os.FileInfo) bool {
	data, ok := st.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
