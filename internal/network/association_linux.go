package network

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Association checks grant discovery permission. Ignore relative PATH
// entries and executables that an unprivileged user could replace.
func nmcliPath(fallback string) string {
	if path, err := exec.LookPath("nmcli"); err == nil {
		if trusted := trustedNmcli(path); trusted != "" {
			return trusted
		}
	}
	return trustedNmcli(fallback)
}

func trustedNmcli(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.Base(path) != "nmcli" {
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

func association(i net.Interface) string {
	path := nmcliPath("/usr/bin/nmcli")
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// Never initiate a scan. NetworkManager's active protected AP is required.
	c := exec.CommandContext(ctx, path, "-t", "-f", "ACTIVE,BSSID,SECURITY", "device", "wifi", "list", "ifname", i.Name, "--rescan", "no")
	c.Env = []string{"LC_ALL=C"}
	out, e := c.Output()
	if e != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "yes:") && (strings.Contains(line, "WPA2") || strings.Contains(line, "WPA3")) {
			fields := strings.SplitN(strings.ReplaceAll(line, `\:`, ":"), ":", 8)
			if len(fields) != 8 {
				return ""
			}
			mac, err := net.ParseMAC(strings.Join(fields[1:7], ":"))
			if err != nil || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" {
				return ""
			}
			return line
		}
	}
	return ""
}
