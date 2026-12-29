//go:build darwin && cgo

package browser

/*
#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>

// The browser is never launched. Prefer the app's local Finder icon, which
// also covers asset catalogs and icons that have no standalone .icns file.
static NSData *renderMacIcon(NSString *path) {
    @autoreleasepool {
        @try {
            NSImage *image = [NSWorkspace.sharedWorkspace iconForFile:path];
            if (!image.valid) return nil;
            // Enough source pixels for a 32-point icon on a Retina display.
            const NSInteger side = 64;
            NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc]
                initWithBitmapDataPlanes:NULL pixelsWide:side pixelsHigh:side
                bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO
                colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
            if (!bitmap) return nil;
            NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:bitmap];
            if (!context) return nil;
            [NSGraphicsContext saveGraphicsState];
            @try {
                NSGraphicsContext.currentContext = context;
                context.imageInterpolation = NSImageInterpolationHigh;
                NSRect rect = NSMakeRect(0,0,side,side);
                [[NSColor clearColor] setFill];
                NSRectFillUsingOperation(rect, NSCompositingOperationCopy);
                [image drawInRect:rect fromRect:NSZeroRect operation:NSCompositingOperationCopy
                         fraction:1 respectFlipped:NO hints:nil];
            } @finally {
                [NSGraphicsContext restoreGraphicsState];
            }
            return [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        } @catch (NSException *exception) {
            return nil;
        }
    }
}

static void *copyMacIcon(const char *file, int *length) {
    @autoreleasepool {
        NSString *path = [NSString stringWithUTF8String:file];
        if (!path) return NULL;
        __block NSData *data = nil;
        if (NSThread.isMainThread || NSApp == nil || !NSApp.running) {
            data = renderMacIcon(path);
        } else {
            dispatch_semaphore_t done = dispatch_semaphore_create(0);
            dispatch_async(dispatch_get_main_queue(), ^{
                data = renderMacIcon(path);
                dispatch_semaphore_signal(done);
            });
            if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC)) != 0)
                return NULL;
        }
        if (!data || !data.length || data.length > 128*1024) return NULL;
        void *copy = malloc(data.length);
        if (!copy) return NULL;
        memcpy(copy,data.bytes,data.length);
        *length = (int)data.length;
        return copy;
    }
}
*/
import "C"

import "unsafe"

var macIcons macIconCache

func nativeIconPNG(app string) []byte {
	path := C.CString(app)
	defer C.free(unsafe.Pointer(path))
	var size C.int
	data := C.copyMacIcon(path, &size)
	if data == nil {
		return nil
	}
	defer C.free(data)
	return C.GoBytes(data, size)
}

// IconPNG returns the selected installation's icon or the panel's default
// globe on failure. Paths supplied by the UI are never accepted.
func IconPNG(b Browser) []byte {
	return macIcons.get(b, applicationRoots(), readMacInfo, nativeIconPNG)
}
