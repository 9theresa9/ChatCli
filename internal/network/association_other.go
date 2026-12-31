//go:build !linux && !windows

package network

import "net"

func association(net.Interface) string { return "" }
