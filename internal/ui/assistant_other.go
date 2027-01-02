//go:build !linux

package ui

// Do not substitute a temporary file or put chat data in command arguments
// on systems without a trusted runner and /dev/stdin support.
func completionPath() string { return "" }
