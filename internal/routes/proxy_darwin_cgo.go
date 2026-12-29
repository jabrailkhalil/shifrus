//go:build darwin && cgo

package routes

/*
#cgo darwin LDFLAGS: -framework SystemConfiguration -framework CoreFoundation
#include <SystemConfiguration/SystemConfiguration.h>

// No network test, PAC execution, URL construction or string conversion.
// Read only the five enable flags and discard the snapshot immediately.
enum { malformedProxy = 1u << 5 };

static unsigned enabledProxyBits(CFDictionaryRef config) {
    const CFStringRef keys[] = {
        kSCPropNetProxiesHTTPEnable,
        kSCPropNetProxiesHTTPSEnable,
        kSCPropNetProxiesSOCKSEnable,
        kSCPropNetProxiesProxyAutoConfigEnable,
        kSCPropNetProxiesProxyAutoDiscoveryEnable
    };
    unsigned bits = 0;
    for (unsigned i = 0; i < sizeof(keys) / sizeof(keys[0]); ++i) {
        CFTypeRef value = CFDictionaryGetValue(config, keys[i]);
        if (!value) continue;
        int flag = -1;
        if (CFGetTypeID(value) == CFBooleanGetTypeID()) {
            flag = CFBooleanGetValue((CFBooleanRef)value) ? 1 : 0;
        } else if (CFGetTypeID(value) == CFNumberGetTypeID()) {
            if (!CFNumberGetValue((CFNumberRef)value, kCFNumberIntType, &flag)) flag = -1;
        }
        if (flag == 1) bits |= 1u << i;
        else if (flag != 0) bits |= malformedProxy;
    }
    return bits;
}

static void proxyForScope(const void *key, const void *value, void *ctx) {
    (void)key;
    unsigned *bits = ctx;
    if (value && CFGetTypeID(value) == CFDictionaryGetTypeID())
        *bits |= enabledProxyBits((CFDictionaryRef)value);
    else
        *bits |= malformedProxy;
}

static unsigned systemProxyEnableBits(void) {
    CFDictionaryRef snapshot = SCDynamicStoreCopyProxies(NULL);
    if (!snapshot) return malformedProxy;
    unsigned bits = enabledProxyBits(snapshot);
    // Interface-specific or supplemental flags can override global values.
    // The scope's identity and proxy settings are never sent back to Go.
    const CFStringRef groups[] = {CFSTR("__SCOPED__"), CFSTR("__SERVICES__"), CFSTR("__SUPPLEMENTAL__")};
    for (unsigned i = 0; i < sizeof(groups) / sizeof(groups[0]); ++i) {
        CFTypeRef group = CFDictionaryGetValue(snapshot, groups[i]);
        if (!group) continue;
        if (CFGetTypeID(group) == CFDictionaryGetTypeID()) {
            CFDictionaryApplyFunction((CFDictionaryRef)group, proxyForScope, &bits);
        } else if (CFGetTypeID(group) == CFArrayGetTypeID()) {
            CFArrayRef scopes = (CFArrayRef)group;
            CFIndex count = CFArrayGetCount(scopes);
            for (CFIndex j = 0; j < count; ++j)
                proxyForScope(NULL, CFArrayGetValueAtIndex(scopes,j), &bits);
        } else bits |= malformedProxy;
    }
    CFRelease(snapshot);
    return bits;
}
*/
import "C"

func systemProxyFlags() proxyFlags {
	return proxyFlags(C.systemProxyEnableBits())
}
