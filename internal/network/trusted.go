package network

import (
	"crypto/sha256"
	"fmt"
	"net"
)

// Trust only a protected association on the same interface and subnet.
// This is a discovery permission, never a replacement for Noise.
func (a Adapter) fingerprint(profile string) string {
	if !a.IsLAN() || profile == "" || len(a.Interface.HardwareAddr) == 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%s/%s/%q", a.Interface.Name, a.Interface.HardwareAddr, a.prefix, profile))))
}
func (a Adapter) NetworkID() string {
	if !a.IsLAN() {
		return ""
	}
	return a.fingerprint(association(a.Interface))
}
func TrustedAdapter(id string) (Adapter, bool) {
	if id == "" {
		return Adapter{}, false
	}
	list, _ := Adapters(true)
	for _, a := range list {
		if a.NetworkID() == id {
			return a, true
		}
	}
	return Adapter{}, false
}
func (a Adapter) stillTrusted(id string) bool {
	if !a.IsLAN() {
		return false
	}
	i, e := net.InterfaceByIndex(a.Interface.Index)
	if e != nil || i.Name != a.Interface.Name || i.HardwareAddr.String() != a.Interface.HardwareAddr.String() {
		return false
	}
	addrs, e := i.Addrs()
	if e != nil {
		return false
	}
	for _, addr := range addrs {
		ip, sub, e := net.ParseCIDR(addr.String())
		if e == nil && ip.Equal(a.IP) && sub.String() == a.prefix.String() {
			return id != "" && a.NetworkID() == id
		}
	}
	return false
}
func (r *Radar) Guard(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trusted = id
}
func (r *Radar) permitted(a Adapter) bool {
	r.mu.Lock()
	id := r.trusted
	r.mu.Unlock()
	if id == "" || a.stillTrusted(id) {
		return true
	}
	r.Revoke()
	return false
}

func (r *Radar) Revoke() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.trusted == "" {
		r.mu.Unlock()
		return
	}
	r.nearby = nil
	r.failed = true
	r.mu.Unlock()
	r.Close()
}

func (r *Radar) Paused() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.trusted != "" && r.failed
}
