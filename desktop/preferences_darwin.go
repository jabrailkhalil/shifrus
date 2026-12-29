//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>

// Preserve absence separately from false. Reject non-boolean values, even
// numeric 0/1, rather than changing the type of someone's preference on undo.
static int macPref(const char *domain, const char *name, int write) {
    CFStringRef app = strcmp(domain, "NSGlobalDomain") == 0 ?
        CFRetain(kCFPreferencesAnyApplication) : CFStringCreateWithCString(NULL,domain,kCFStringEncodingUTF8);
    CFStringRef key = CFStringCreateWithCString(NULL,name,kCFStringEncodingUTF8);
    CFStringRef user = kCFPreferencesCurrentUser, host = kCFPreferencesAnyHost;
    int out = -2;
    if (!app || !key) goto done;
    if (CFPreferencesAppValueIsForced(key,app)) {out=-3; goto done;}
    if (!CFPreferencesSynchronize(app,user,host)) goto done;
    if (write>=-1) {
        CFPreferencesSetValue(key,write<0?NULL:(write?kCFBooleanTrue:kCFBooleanFalse),app,user,host);
        if (!CFPreferencesSynchronize(app,user,host)) goto done;
    }
    CFPropertyListRef raw = CFPreferencesCopyValue(key,app,user,host);
    if (!raw) out=-1;
    else {
        if (CFGetTypeID(raw)==CFBooleanGetTypeID()) out=CFBooleanGetValue(raw)?1:0;
        CFRelease(raw);
    }
done:
    if (key) CFRelease(key);
    if (app) CFRelease(app);
    return out;
}
*/
import "C"
import "unsafe"

func preferenceValue(s settingSpec, write int) int {
	domain, key := C.CString(s.path), C.CString(s.name)
	defer C.free(unsafe.Pointer(domain))
	defer C.free(unsafe.Pointer(key))
	return int(C.macPref(domain, key, C.int(write)))
}
