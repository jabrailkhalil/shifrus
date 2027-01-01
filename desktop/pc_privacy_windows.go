package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

var (
	getTCPTable  = browser.SystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	imageQuery   = browser.SystemDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
	settingsOpen = browser.SystemDLL("shell32.dll").NewProc("ShellExecuteW")
)

// This only checks for the system launcher. Feature availability and
// virtualization support can still vary. Do not start it during discovery.
var sandboxLauncher = sync.OnceValue(func() bool {
	dir := filepath.Dir(browser.SystemDLL("kernel32.dll").Name)
	for _, name := range []string{"WindowsSandbox.exe", "WindowsSandboxClient.exe"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
})

// IP Helper may grow the table between the size request and second call.
func readTable(family uintptr) ([]byte, error) {
	var size uint32
	var buf []byte
	for i := 0; i < 5; i++ {
		var ptr unsafe.Pointer
		if len(buf) > 0 {
			ptr = unsafe.Pointer(&buf[0])
		}
		rc, _, _ := getTCPTable.Call(uintptr(ptr), uintptr(unsafe.Pointer(&size)), 0, family, 4, 0) // OWNER_PID_CONNECTIONS
		if rc == 0 && size <= uint32(len(buf)) {
			return buf[:size], nil
		}
		if rc != uintptr(syscall.ERROR_INSUFFICIENT_BUFFER) || size < 4 || size > 32<<20 {
			break
		}
		buf = make([]byte, size)
	}
	return nil, errors.New("TCP snapshot unavailable")
}
func connectionOwner(pid uint32) string {
	const queryLimitedInformation = 0x1000
	if pid == 0 {
		return ""
	}
	process, err := syscall.OpenProcess(queryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(process)
	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	ok, _, _ := imageQuery.Call(uintptr(process), 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size > uint32(len(buffer)) {
		return ""
	}
	return syscall.UTF16ToString(buffer[:size])
}
func snapshotConnections() (connectionSummary, error) {
	counts, partial, err := tcpCounts()
	if err != nil {
		return connectionSummary{}, err
	}
	return connectionSummary{Apps: groupConnections(counts, connectionOwner), Partial: partial}, nil
}
func tcpCounts() (map[uint32]int, bool, error) {
	counts := map[uint32]int{}
	missed := 0
	for _, af := range []uintptr{syscall.AF_INET, syscall.AF_INET6} {
		table, err := readTable(af)
		if err != nil || countTable(table, af == syscall.AF_INET6, counts) != nil {
			missed++
		}
	}
	if missed == 2 {
		return nil, true, errors.New("no TCP table")
	}
	return counts, missed == 1, nil
}

func openPrivacySetting(uri string) bool {
	target, err := syscall.UTF16PtrFromString(uri)
	if err != nil {
		return false
	}
	result, _, _ := settingsOpen.Call(0, 0, uintptr(unsafe.Pointer(target)), 0, 0, 1)
	return result > 32
}
