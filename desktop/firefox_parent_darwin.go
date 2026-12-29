//go:build darwin && cgo

package main

/*
#include <stdint.h>
#include <libproc.h>
*/
import "C"

import (
	"os"
	"unsafe"
)

// proc_pidpath returns the executable, independent of argv[0]. A missing
// or inaccessible parent cannot start a native messaging session.
func firefoxParentPath() string {
	var buf [C.PROC_PIDPATHINFO_MAXSIZE]C.char
	if C.proc_pidpath(C.int(os.Getppid()), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf))) <= 0 {
		return ""
	}
	return C.GoString(&buf[0])
}
