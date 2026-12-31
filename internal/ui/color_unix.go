//go:build !windows

package ui

import "os"

func supportsVT(_ uintptr) bool { return os.Getenv("TERM") != "dumb" }
