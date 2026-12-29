//go:build darwin && cgo

package browser

/*
#cgo darwin LDFLAGS: -framework CoreFoundation -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// Read both XML and binary property lists as data. Avoid NSBundle's cache:
// a browser can be moved, upgraded or replaced while the panel is open.
static char *macBrowserInfo(const char *file) {
    @autoreleasepool {
        NSString *path = [NSString stringWithUTF8String:file];
        if (!path) return NULL;
        NSDictionary *plist = [NSDictionary dictionaryWithContentsOfURL:[NSURL fileURLWithPath:path] error:NULL];
        NSArray *keys = @[@"CFBundleIdentifier", @"CFBundleExecutable", @"CFBundlePackageType"];
        NSMutableArray *values = [NSMutableArray arrayWithCapacity:3];
        for (NSString *key in keys) {
            NSString *value = plist[key];
            if (![value isKindOfClass:NSString.class] || value.length == 0 || value.length > 255 ||
                [value rangeOfCharacterFromSet:NSCharacterSet.controlCharacterSet].location != NSNotFound) return NULL;
            [values addObject:value];
        }
        const char *result = [[values componentsJoinedByString:@"\n"] UTF8String];
        return result ? strdup(result) : NULL;
    }
}

static int macBrowserPolicy(const char *domain, int firefox, int edge, int privateMode) {
    @autoreleasepool {
        NSString *app = [NSString stringWithUTF8String:domain];
        if (!app) return 2;
        CFStringRef appID = (__bridge CFStringRef)app;
        // A managed user-data location can supersede --user-data-dir.
        // Do not open the normal profile even in a non-private mode.
        if (!firefox) {
            id dir = CFBridgingRelease(CFPreferencesCopyAppValue(CFSTR("UserDataDir"), appID));
            if (dir != nil) return 2;
        }
        if (!privateMode) return 0;
        NSString *name = firefox ? @"DisablePrivateBrowsing" :
                          (edge ? @"InPrivateModeAvailability" : @"IncognitoModeAvailability");
        id mode = CFBridgingRelease(CFPreferencesCopyAppValue((__bridge CFStringRef)name, appID));
        if (mode != nil && (![mode isKindOfClass:NSNumber.class] ||
            (![mode isEqual:@0] && (firefox || ![mode isEqual:@2])))) return 1;

        // Presence is sufficient. Never copy or log managed URL lists.
        NSArray *keys = firefox ? @[@"Cookies", @"Preferences", @"DisablePrivateBrowsing"]
             : @[@"DefaultCookiesSetting", @"BlockThirdPartyCookies", @"CookiesAllowedForUrls",
                 @"CookiesSessionOnlyForUrls", @"CookiesBlockedForUrls", @"ThirdPartyCookiesAllowedForUrls"];
        for (NSString *key in keys) {
            if ([key isEqualToString:name]) continue;
            if (CFPreferencesAppValueIsForced((__bridge CFStringRef)key, appID)) return 2;
        }
        return 0;
    }
}
*/
import "C"

import (
	"os"
	"strings"
	"unsafe"
)

func readMacInfo(path string) (macInfo, error) {
	file := C.CString(path)
	defer C.free(unsafe.Pointer(file))
	data := C.macBrowserInfo(file)
	if data == nil {
		return macInfo{}, os.ErrInvalid
	}
	defer C.free(unsafe.Pointer(data))
	parts := strings.Split(C.GoString(data), "\n")
	if len(parts) != 3 {
		return macInfo{}, os.ErrInvalid
	}
	return macInfo{parts[0], parts[1], parts[2]}, nil
}

func macManaged(domain string, firefox, edge, privateMode bool) error {
	app := C.CString(domain)
	defer C.free(unsafe.Pointer(app))
	flag := func(b bool) C.int {
		if b {
			return 1
		}
		return 0
	}
	switch C.macBrowserPolicy(app, flag(firefox), flag(edge), flag(privateMode)) {
	case 0:
		return nil
	case 1:
		return ErrPrivateDisabled
	default:
		return ErrPrivateUnsupported
	}
}

func macPolicy(family string) error {
	switch family {
	case "chrome":
		return macManaged("com.google.Chrome", false, false, true)
	case "edge":
		return macManaged("com.microsoft.edgemac", false, true, true)
	case "firefox", "firefox-esr":
		if err := macManaged("org.mozilla.firefox", true, false, true); err != nil {
			return err
		}
		return macManaged("org.mozilla.firefoxesr", true, false, true)
	}
	return ErrPrivateUnsupported
}

func checkDataPolicy(browser Browser) error {
	if browser.Firefox() {
		return nil
	}
	for _, c := range macCandidates {
		if c.id == browser.ID {
			for _, domain := range c.identifiers {
				if err := macManaged(domain, false, false, false); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return os.ErrInvalid
}
