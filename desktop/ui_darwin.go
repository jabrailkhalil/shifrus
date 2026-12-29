//go:build darwin && cgo

package main

/*
#cgo darwin CFLAGS: -x objective-c -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <stdatomic.h>

static _Atomic bool gStopRequested = false;
static BOOL gRunLoopActive = NO;

static void stopMainRunLoop(void) {
	NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
										location:NSZeroPoint
								   modifierFlags:0
									   timestamp:0
									windowNumber:0
										 context:nil
										 subtype:0
										   data1:0
										   data2:0];
	[NSApp stop:nil];
	if (event != nil) {
		[NSApp postEvent:event atStart:YES];
	}
}

@interface AppWindowDelegate : NSObject <NSWindowDelegate, NSApplicationDelegate, WKNavigationDelegate>
@property (nonatomic, weak) NSWindow *mainWindow;
@property (nonatomic, copy) NSString *allowedHost;
@property (nonatomic, copy) NSNumber *allowedPort;
@end

@implementation AppWindowDelegate
- (void)windowWillClose:(NSNotification *)notification {
	stopMainRunLoop();
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
	return YES;
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
	stopMainRunLoop();
	return NSTerminateCancel;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag {
	NSWindow *win = self.mainWindow;
	if (!flag && win != nil) {
		[win makeKeyAndOrderFront:nil];
	}
	return YES;
}

- (void)webView:(WKWebView *)webView
decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction
decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
	NSURL *targetURL = navigationAction.request.URL;
	BOOL allowed = targetURL != nil &&
				   [targetURL.scheme isEqualToString:@"http"] &&
				   [targetURL.host isEqualToString:self.allowedHost] &&
				   (self.allowedPort == nil ? targetURL.port == nil : [targetURL.port isEqualToNumber:self.allowedPort]);
	if (allowed) {
		decisionHandler(WKNavigationActionPolicyAllow);
	} else {
		decisionHandler(WKNavigationActionPolicyCancel);
	}
}
@end

static void runNativeWebView(const char *urlCStr) {
	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		[app setActivationPolicy:NSApplicationActivationPolicyRegular];
		[app setAppearance:[NSAppearance appearanceNamed:NSAppearanceNameDarkAqua]];

		NSMenu *menubar = [[NSMenu alloc] init];
		NSMenuItem *appMenuItem = [[NSMenuItem alloc] init];
		[menubar addItem:appMenuItem];
		[app setMainMenu:menubar];
		NSMenu *appMenu = [[NSMenu alloc] init];
		NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"Quit Shifrus"
														  action:@selector(terminate:)
												   keyEquivalent:@"q"];
		[appMenu addItem:quitItem];
		[appMenuItem setSubmenu:appMenu];

		NSRect frame = NSMakeRect(0, 0, 380, 440);
		NSWindowStyleMask style = NSWindowStyleMaskTitled |
								  NSWindowStyleMaskClosable |
								  NSWindowStyleMaskMiniaturizable;

		NSWindow *window = [[NSWindow alloc] initWithContentRect:frame
													   styleMask:style
														 backing:NSBackingStoreBuffered
														   defer:NO];
		[window setReleasedWhenClosed:NO];
		[window setTitle:@"Shifrus"];
		[window setLevel:NSFloatingWindowLevel];
		[window setTitlebarAppearsTransparent:YES];
		[window setBackgroundColor:[NSColor colorWithSRGBRed:13.0/255.0
													   green:13.0/255.0
														blue:15.0/255.0
													   alpha:1.0]];
		[window center];

		WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
		WKWebView *webView = [[WKWebView alloc] initWithFrame:[[window contentView] bounds]
												configuration:config];
		[webView setAutoresizingMask:NSViewWidthSizable | NSViewHeightSizable];
		[webView setValue:@NO forKey:@"drawsBackground"];

		NSString *urlStr = [NSString stringWithUTF8String:urlCStr];
		NSURL *url = [NSURL URLWithString:urlStr];

		AppWindowDelegate *delegate = [[AppWindowDelegate alloc] init];
		delegate.mainWindow = window;
		delegate.allowedHost = url.host;
		delegate.allowedPort = url.port;
		[webView setNavigationDelegate:delegate];
		[window setDelegate:delegate];
		[app setDelegate:delegate];

		if (url != nil) {
			NSURLRequest *req = [NSURLRequest requestWithURL:url];
			[webView loadRequest:req];
		}

		[[window contentView] addSubview:webView];

		[window makeKeyAndOrderFront:nil];
		[app activateIgnoringOtherApps:YES];

		if (!atomic_load(&gStopRequested)) {
			gRunLoopActive = YES;
			[app run];
			gRunLoopActive = NO;
		}

		[webView setNavigationDelegate:nil];
		[window setDelegate:nil];
		[app setDelegate:nil];
	}
}

static void stopNativeWebView(void) {
	atomic_store(&gStopRequested, true);
	dispatch_async(dispatch_get_main_queue(), ^{
		if (gRunLoopActive && NSApp != nil) {
			stopMainRunLoop();
		}
	});
}
*/
import "C"

import (
	"context"
	"unsafe"
)

func preflightUI() bool {
	return false
}

func runUI(ctx context.Context, cancel context.CancelFunc, _ *appState, url, _ string) {
	stopDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			C.stopNativeWebView()
		case <-stopDone:
		}
	}()

	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cURL))
	C.runNativeWebView(cURL)

	close(stopDone)
	cancel()
}
