//go:build !windows

package transfer

// There is no portable trusted desktop image handler.
func showImage(string) bool { return false }
