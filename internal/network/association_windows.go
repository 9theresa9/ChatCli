package network

import (
	"fmt"
	"golang.org/x/sys/windows"
	"net"
	"unsafe"
)

// Native WLAN APIs return the active connection, without scanning. Access
// may be denied by Windows location policy, in which case auto-join stays off.
func association(i net.Interface) string {
	ip := windows.NewLazySystemDLL("iphlpapi.dll")
	wlan := windows.NewLazySystemDLL("wlanapi.dll")
	var luid uint64
	var guid windows.GUID
	if rc, _, _ := ip.NewProc("ConvertInterfaceIndexToLuid").Call(uintptr(i.Index), uintptr(unsafe.Pointer(&luid))); rc != 0 {
		return ""
	}
	if rc, _, _ := ip.NewProc("ConvertInterfaceLuidToGuid").Call(uintptr(unsafe.Pointer(&luid)), uintptr(unsafe.Pointer(&guid))); rc != 0 {
		return ""
	}
	var api uint32
	var handle uintptr
	open := wlan.NewProc("WlanOpenHandle")
	if open.Find() != nil {
		return ""
	}
	if rc, _, _ := open.Call(2, 0, uintptr(unsafe.Pointer(&api)), uintptr(unsafe.Pointer(&handle))); rc != 0 {
		return ""
	}
	defer wlan.NewProc("WlanCloseHandle").Call(handle, 0)
	// WLAN_CONNECTION_ATTRIBUTES, including DOT11_SSID and the BSSID.
	type connection struct {
		State, Mode                  uint32
		Profile                      [256]uint16
		Length                       uint32
		SSID                         [32]byte
		BSS                          uint32
		MAC                          [6]byte
		Phy, Index, Quality, Rx, Tx  uint32
		Security, OneX, Auth, Cipher uint32
	}
	var data *connection
	var size uint32
	if rc, _, _ := wlan.NewProc("WlanQueryInterface").Call(handle, uintptr(unsafe.Pointer(&guid)), 7, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&data)), 0); rc != 0 || data == nil {
		return ""
	}
	defer wlan.NewProc("WlanFreeMemory").Call(uintptr(unsafe.Pointer(data)))
	if uintptr(size) < unsafe.Sizeof(*data) || data.State != 1 || data.Security == 0 || (data.Auth != 6 && data.Auth != 7 && data.Auth != 8 && data.Auth != 9 && data.Auth != 11) || data.Cipher == 0 || data.MAC[0]&1 != 0 || data.Length == 0 || data.Length > 32 || data.MAC == [6]byte{} {
		return ""
	}
	return fmt.Sprintf("%x/%x/%d/%d", data.SSID[:data.Length], data.MAC, data.Auth, data.Cipher)
}
