package network

import (
	"net"
	"testing"
)

func TestTrustedNetworkChange(t *testing.T) {
	ip, prefix, _ := net.ParseCIDR("192.168.1.8/24")
	a := Adapter{Interface: net.Interface{Index: 14, Name: "mock", HardwareAddr: net.HardwareAddr{1, 2, 3, 4, 5, 6}}, IP: ip, prefix: prefix}
	id := a.fingerprint("protected-a")
	if id == "" || a.fingerprint("") != "" || a.fingerprint("protected-b") == id {
		t.Fatal("network ambiguity")
	}
	a.Interface.Name = "other"
	if a.fingerprint("protected-a") == id {
		t.Fatal("changed adapter")
	}
	if _, ok := TrustedAdapter(""); ok {
		t.Fatal("no consent")
	}
}
