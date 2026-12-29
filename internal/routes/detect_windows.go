package routes

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

func discoveryWindows() (signals, string) {
	s := environment()
	var cfg struct {
		Detect             int32
		PAC, Proxy, Bypass *uint16
	}
	get := browser.SystemDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	if err := get.Find(); err == nil {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&cfg)))
		if ok != 0 {
			s.proxy = s.proxy || cfg.PAC != nil || cfg.Proxy != nil
			s.uncertain = s.uncertain || cfg.PAC != nil
			free := browser.SystemDLL("kernel32.dll").NewProc("GlobalFree")
			for _, v := range []*uint16{cfg.PAC, cfg.Proxy, cfg.Bypass} {
				if v != nil {
					free.Call(uintptr(unsafe.Pointer(v)))
				}
			}
		}
	}
	ifaces, _ := net.Interfaces()
	for _, v := range ifaces {
		if v.Flags&net.FlagUp == 0 || v.Flags&net.FlagLoopback != 0 {
			continue
		}
		for _, hint := range []string{"tun", "clash", "vpn", "mihomo", "wireguard", "tailscale", "singbox", "sing-box", "v2ray"} {
			if strings.Contains(strings.ToLower(v.Name), hint) {
				s.tunnel = true
			}
		}
	}
	var exe string
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return s, exe
	}
	defer syscall.CloseHandle(snap)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = syscall.Process32First(snap, &entry); err == nil; err = syscall.Process32Next(snap, &entry) {
		var client string
		switch strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:])) {
		case "flclash.exe":
			client = "FlClash"
		case "clash-verge.exe":
			client = "Clash Verge"
		case "v2rayn.exe":
			client = "v2rayN"
		default:
			continue
		}
		if s.client != "" && s.client != client {
			s.client = "multiple"
			s.uncertain = true
			return s, ""
		}
		s.client = client
		if client == "v2rayN" {
			h, e := syscall.OpenProcess(0x1000, false, entry.ProcessID)
			if e != nil {
				continue
			}
			var buf [1024]uint16
			n := uint32(len(buf))
			ok, _, _ := browser.SystemDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
			syscall.CloseHandle(h)
			if ok != 0 && n <= uint32(len(buf)) {
				exe = syscall.UTF16ToString(buf[:n])
			}
		}
	}
	return s, exe
}

// A browser can follow the Windows proxy while net/http (configured with
// ProxyFromEnvironment) goes directly. Without a tunnel the proxy client's
// rules alone cannot tell us how a geolocation request would be routed.
func (s signals) canUseClientRules() bool {
	return s.tunnel && !s.uncertain
}

func discover() (signals, profile) {
	s, exe := discoveryWindows()
	if !s.canUseClientRules() {
		return s, profile{}
	}
	dir, e := os.UserConfigDir()
	if e != nil {
		return s, profile{}
	}
	switch s.client {
	case "FlClash":
		return s, flClash(filepath.Join(dir, "com.follow", "clash"))
	case "Clash Verge":
		root := filepath.Join(dir, "io.github.clash-verge-rev.clash-verge-rev")
		return s, yamlProfile(readLocal(root, "clash-verge.yaml", 4<<20), nil, providerFiles(root))
	case "v2rayN":
		if exe != "" {
			raw := readLocal(filepath.Dir(exe), "binConfigs/config.json", 4<<20)
			return s, jsonProfile(raw)
		}
	}
	return s, profile{}
}
