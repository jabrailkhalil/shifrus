package main

import (
	"io"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

type protectionSnapshot struct {
	Antivirus string `json:"antivirus"`
	Firewall  string `json:"firewall"`
	Defender  string `json:"defender"`
}

func protectionStatus() protectionSnapshot {
	return protectionSnapshot{providerHealth(4), providerHealth(1), defenderService()}
}

func providerHealth(provider uintptr) string {
	proc := browser.SystemDLL("wscapi.dll").NewProc("WscGetSecurityProviderHealth")
	if proc.Find() != nil {
		return "unknown"
	}
	health := ^uint32(0)
	hr, _, _ := proc.Call(provider, uintptr(unsafe.Pointer(&health)))
	return healthLabel(hr, health)
}

func healthLabel(hr uintptr, health uint32) string {
	// Even S_FALSE supplies an output value when Security Center is down.
	if hr != 0 {
		return "unknown"
	}
	switch health {
	case 0:
		return "good"
	case 1:
		return "unmonitored"
	case 2:
		return "poor"
	case 3:
		return "snoozed"
	}
	return "unknown"
}

func defenderService() string {
	closeHandle := registryLib.NewProc("CloseServiceHandle")
	manager, _, _ := registryLib.NewProc("OpenSCManagerW").Call(0, 0, 1) // SC_MANAGER_CONNECT
	if manager == 0 {
		return "unknown"
	}
	defer closeHandle.Call(manager)
	name := syscall.StringToUTF16Ptr("WinDefend")
	service, _, _ := registryLib.NewProc("OpenServiceW").Call(manager, uintptr(unsafe.Pointer(name)), 4) // SERVICE_QUERY_STATUS
	if service == 0 {
		return "unknown"
	}
	defer closeHandle.Call(service)
	var status [7]uint32 // SERVICE_STATUS
	ok, _, _ := registryLib.NewProc("QueryServiceStatus").Call(service, uintptr(unsafe.Pointer(&status)))
	if ok != 0 {
		switch status[1] {
		case 1:
			return "stopped"
		case 4:
			return "running"
		}
	}
	return "unknown"
}

const amsiMaxSize = 64 << 20

// AMSI is a content check through a Windows provider. Never interpret a
// successful API call as proof that a provider examined or cleared the file.
func amsiCheck(f *os.File, size int64) string {
	if size <= 0 || size > amsiMaxSize {
		return "size"
	}
	dll := browser.SystemDLL("amsi.dll")
	initProc := dll.NewProc("AmsiInitialize")
	scan := dll.NewProc("AmsiScanBuffer")
	release := dll.NewProc("AmsiUninitialize")
	if initProc.Find() != nil || scan.Find() != nil || release.Find() != nil {
		return "unavailable"
	}
	var handle uintptr
	app := syscall.StringToUTF16Ptr("Shifrus")
	hr, _, _ := initProc.Call(uintptr(unsafe.Pointer(app)), uintptr(unsafe.Pointer(&handle)))
	if hr != 0 || handle == 0 {
		return "unavailable"
	}
	defer release.Call(handle)
	buf := make([]byte, int(size))
	defer clear(buf)
	if _, err := io.ReadFull(io.NewSectionReader(f, 0, size), buf); err != nil {
		return "unavailable"
	}
	name, err := syscall.UTF16PtrFromString(f.Name())
	if err != nil {
		return "unavailable"
	}
	result := ^uint32(0)
	hr, _, _ = scan.Call(handle, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(buf)
	return amsiLabel(hr, result)
}

func amsiLabel(hr uintptr, result uint32) string {
	switch {
	case hr != 0 || result == ^uint32(0):
		return "unavailable"
	case result >= 32768:
		return "detected"
	case result >= 16384 && result <= 20479:
		return "blocked"
	case result <= 1:
		return "noSignal"
	default:
		return "inconclusive"
	}
}
