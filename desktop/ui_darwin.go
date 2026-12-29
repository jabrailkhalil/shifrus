//go:build darwin && cgo

package main

/*
#cgo darwin CFLAGS: -x objective-c -fobjc-arc -fblocks
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
#include <stdio.h>

extern char *shifrusMacPanelEntry(uintptr_t handle, int recovery);

static _Atomic bool gStopRequested = false;
static _Atomic bool gTrayReady = false;
static dispatch_semaphore_t gQuitRequest;
static BOOL gRunning = NO;
static NSString *const activationName = @"app.shifrus.show-panel";

static BOOL prefersRussian(void) {
    return [NSLocale.preferredLanguages.firstObject hasPrefix:@"ru"];
}

static void stopMainRunLoop(void) {
    [NSApp stop:nil];
    NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                 location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
                 context:nil subtype:0 data1:0 data2:0];
    if (event) [NSApp postEvent:event atStart:YES];
}

// AppKit keeps its accessible traffic lights and window shortcuts.
static const CGFloat titleHeight = 32;
@interface ShifrusTitleStrip : NSView
@end
@implementation ShifrusTitleStrip
- (BOOL)mouseDownCanMoveWindow { return YES; }
- (void)mouseDown:(NSEvent *)event { [self.window performWindowDragWithEvent:event]; }
- (void)drawRect:(NSRect)dirty {
    [[NSColor colorWithSRGBRed:0.036 green:0.036 blue:0.043 alpha:1] setFill];
    NSRectFill(self.bounds);
    [[NSColor colorWithWhite:1 alpha:0.09] setFill];
    NSRectFill(NSMakeRect(0,0,self.bounds.size.width,0.5));
    NSDictionary *attrs = @{NSFontAttributeName:[NSFont systemFontOfSize:12 weight:NSFontWeightSemibold],
        NSForegroundColorAttributeName:[NSColor colorWithWhite:0.9 alpha:1]};
    NSString *title = @"Shifrus";
    NSSize size = [title sizeWithAttributes:attrs];
    CGFloat x = NSMidX(self.bounds) - (size.width+19)/2;
    NSImage *shield = [NSImage imageWithSystemSymbolName:@"shield.lefthalf.filled" accessibilityDescription:nil];
    if (shield) [shield drawInRect:NSMakeRect(x,9,13,14)];
    [title drawAtPoint:NSMakePoint(x+19,floor((titleHeight-size.height)/2)) withAttributes:attrs];
}
@end

@interface AppWindowDelegate : NSObject <NSWindowDelegate, NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate>
@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) NSStatusItem *status;
@property (nonatomic, strong) WKWebView *web;
@property (nonatomic, strong) NSURL *startURL;
@property (nonatomic) uintptr_t source;
@property (nonatomic) BOOL closing;
@property (nonatomic) BOOL requestedTray;
@property (nonatomic) BOOL smoke;
@property (nonatomic) BOOL smokeDone;
@property (nonatomic) BOOL smokeStarted;
@property (nonatomic) BOOL smokeRecovered;
@end

static AppWindowDelegate *owner;
static _Atomic int lastMenuMode = 0;

static NSString *menuModeText(void) {
    BOOL ru = prefersRussian();
    switch (atomic_load(&lastMenuMode)) {
        case 1:return ru?@"Щит выключен":@"Shield off";
        case 2:return ru?@"Щит включён":@"Shield on";
        case 3:return ru?@"Проверьте защиту":@"Check protection";
        case 4:return ru?@"Щит выключен · Фильтр работает":@"Shield off · Filter active";
        default:return ru?@"Статус щита не проверен":@"Shield not checked";
    }
}

static void refreshStatusItem(void) {
    NSStatusBarButton *button=owner.status.button;
    if (!button) return;
    NSString *symbol=@"shield";
    switch (atomic_load(&lastMenuMode)) {
        case 2:symbol=@"checkmark.shield.fill";break;
        case 3:symbol=@"exclamationmark.shield";break;
        case 4:symbol=@"shield.lefthalf.filled";break;
    }
    button.image=[NSImage imageWithSystemSymbolName:symbol accessibilityDescription:menuModeText()];
    button.title=button.image?@"":@"S";
    button.toolTip=[NSString stringWithFormat:@"Shifrus · %@\n%@",menuModeText(),prefersRussian()?@"Правая кнопка открывает меню":@"Right-click for menu"];
}

static void setShieldMode(int mode) {
    atomic_store(&lastMenuMode,mode);
    if (atomic_load(&gTrayReady)) dispatch_async(dispatch_get_main_queue(), ^{ refreshStatusItem(); });
}

@implementation AppWindowDelegate

- (void)discardRenderer {
    self.startURL = nil;
    self.web.navigationDelegate = nil;
    self.web.UIDelegate = nil;
    [self.web stopLoading];
    [self.web removeFromSuperview];
    self.web = nil;
}

- (void)loadPanel:(BOOL)recovery {
    if (self.closing || self != owner || !self.source || atomic_load(&gStopRequested)) return;
    [self discardRenderer];
    char *entry = shifrusMacPanelEntry(self.source, recovery ? 1 : 0);
    if (entry) {
        self.startURL = [NSURL URLWithString:[NSString stringWithUTF8String:entry]];
        free(entry);
    }
    if (!self.startURL) {
        if (self.smoke) {
            fprintf(stderr, "Shifrus WKWebView session unavailable\n");
            stopMainRunLoop();
        } else if (self.window.visible && !self.window.attachedSheet) {
            NSAlert *alert = [NSAlert new];
            alert.messageText = @"Shifrus";
            alert.informativeText = prefersRussian()?@"Не удалось восстановить окно.":@"The window could not be restored.";
            [alert addButtonWithTitle:prefersRussian()?@"Повторить":@"Try Again"];
            [alert addButtonWithTitle:prefersRussian()?@"Отмена":@"Cancel"];
            [alert beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
                if (result == NSAlertFirstButtonReturn && !self.web) [self loadPanel:NO];
            }];
        }
        return;
    }
    // A new document must run session.js again. Navigating a surviving
    // document to another fragment alone would only update its hash.
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    config.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    NSRect frame = self.window.contentView.bounds;
    frame.size.height -= titleHeight;
    WKWebView *web = [[WKWebView alloc] initWithFrame:frame configuration:config];
    web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    web.navigationDelegate = self;
    web.UIDelegate = self;
    self.web = web;
    [self.window.contentView addSubview:web];
    [web loadRequest:[NSURLRequest requestWithURL:self.startURL]];
}

- (void)showPanel:(id)sender {
    if (self.closing) return;
    [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
    if (self.window.miniaturized) [self.window deminiaturize:nil];
    [NSApp activateIgnoringOtherApps:YES];
    [self.window makeKeyAndOrderFront:nil];
    if (!self.web || (!self.web.URL && !self.web.loading && !self.startURL)) [self loadPanel:NO];
}

- (BOOL)windowShouldClose:(NSWindow *)window {
    if (!atomic_load(&gTrayReady)) {
        [NSApp terminate:nil];
    } else {
        [window orderOut:nil];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    }
    return NO;
}

- (void)windowDidMiniaturize:(NSNotification *)notification {
    if (atomic_load(&gTrayReady)) [self.window orderOut:nil];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    return NO;
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    if (!self.closing) {
        self.closing = YES;
        dispatch_semaphore_signal(gQuitRequest);
    }
    // Go restores the recorded settings outside the main queue. A cancelled
    // restore leaves this same window and controller available for another try.
    return NSTerminateCancel;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
    [self showPanel:nil];
    return YES;
}

- (void)statusClick:(id)sender {
    NSEvent *event = NSApp.currentEvent;
    if (event.type == NSEventTypeRightMouseUp || (event.modifierFlags & NSEventModifierFlagControl)) {
        NSMenu *menu = [[NSMenu alloc] init];
        [menu addItemWithTitle:menuModeText() action:nil keyEquivalent:@""];
        [menu addItem:[NSMenuItem separatorItem]];
        NSMenuItem *show = [menu addItemWithTitle:prefersRussian()?@"Открыть Shifrus":@"Show Shifrus"
                                      action:@selector(showPanel:) keyEquivalent:@""];
        show.target = self;
        [menu addItem:[NSMenuItem separatorItem]];
        NSMenuItem *quit = [menu addItemWithTitle:prefersRussian()?@"Выйти из Shifrus":@"Quit Shifrus"
                                      action:@selector(terminate:) keyEquivalent:@""];
        quit.target = NSApp;
        self.status.menu = menu;
        [self.status.button performClick:nil];
        self.status.menu = nil;
    } else {
        [self showPanel:sender];
    }
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    self.status = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
    NSStatusBarButton *button = self.status.button;
    if (button) {
        button.target = self;
        button.action = @selector(statusClick:);
        [button sendActionOn:NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp];
        atomic_store(&gTrayReady, true);
        refreshStatusItem();
    }
    [NSDistributedNotificationCenter.defaultCenter addObserver:self selector:@selector(showPanel:)
                                            name:activationName object:nil];
    if (!self.requestedTray || !button || self.smoke) [self showPanel:nil];
    if (self.smoke) {
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 30*NSEC_PER_SEC), dispatch_get_main_queue(), ^{
            if (!self.smokeDone) {
                fprintf(stderr, "Shifrus smoke timed out waiting for the WKWebView\n");
                stopMainRunLoop();
            }
        });
    }
}

- (void)webView:(WKWebView *)web decidePolicyForNavigationAction:(WKNavigationAction *)action
       decisionHandler:(void (^)(WKNavigationActionPolicy))handler {
    // Only the exact native entry can navigate this view, exactly once.
    BOOL allowed = web == self.web && !self.closing && self.startURL && action.targetFrame.mainFrame &&
        [action.request.HTTPMethod isEqualToString:@"GET"] &&
        [action.request.URL.absoluteString isEqualToString:self.startURL.absoluteString];
    if (allowed) self.startURL = nil;
    handler(allowed ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)web runJavaScriptConfirmPanelWithMessage:(NSString *)message
       initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))handler {
    if (web != self.web || !frame.mainFrame || self.smoke) {handler(NO); return;}
    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Shifrus";
    alert.informativeText = message;
    [alert addButtonWithTitle:prefersRussian()?@"Отмена":@"Cancel"];
    [alert addButtonWithTitle:prefersRussian()?@"Продолжить":@"Continue"];
    [alert beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
        handler(result == NSAlertSecondButtonReturn);
    }];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)web {
    if (web != self.web) return;
    // A cancelled quit will show the panel again. Do not retain a dead view.
    if (self.closing) {[self discardRenderer];return;}
    if (self.smoke) {stopMainRunLoop();return;}
    [self loadPanel:YES];
}

- (void)webView:(WKWebView *)web didFinishNavigation:(WKNavigation *)navigation {
    if (web != self.web || !self.smoke || self.smokeStarted) return;
    self.smokeStarted = YES;
    [self smokePage:0];
}

- (void)smokePage:(NSInteger)page {
    NSArray *checks = @[
        @"!location.hash && document.documentElement.dataset.session==='connected' && document.documentElement.dataset.platform==='darwin' && document.documentElement.dataset.ready==='yes' && visible('protection') && visible('protect') && el('basicTitle').textContent.trim().length>0 && !el('pcButton').disabled && visible('macSection') && el('pcButton').getBoundingClientRect().right < el('macSection').getBoundingClientRect().left",
        @"visible('follow-network') && visible('macSection') && el('macSection').getBoundingClientRect().right < el('pcButton').getBoundingClientRect().left && !el('follow-network').disabled && !visible('follow-ads') && el('checkVersion').disabled",
        @"visible('shieldDetails') && !el('shieldBody').hidden && el('shieldGroups').children.length>=3",
        @"visible('shieldSearch') && !!el('shieldDomains').querySelector('mark') && !!el('matchCount').textContent",
        @"visible('linkInstalled') && visible('prepareExtension') && !visible('extensionDir') && !el('linkInstalled').disabled",
        @"visible('basicList') && !!el('basicList').querySelector('details[open]') && el('basicList').children.length>=5 && !el('basicList').textContent.includes('Windows')",
        @"visible('safariFilter') && visible('safariOpen') && el('pcTitle').textContent==='Safari' && el('privacySafari').textContent.includes('hosts')"
    ];
    NSArray *actions = @[
        @"el('pcButton').click()",
        @"el('choiceFilter').click()",
        @"el('shieldDetails').click(); el('shieldSearch').value='analytics'; el('shieldSearch').dispatchEvent(new Event('input'))",
        @"openFirefoxSetup()",
        @"changeView('details'); el('basicList').querySelector('summary').click()",
        @"changeView('privacy'); showPrivacy('hub'); el('navSafari').click()"
    ];
    NSArray *files = @[@"shifrus-smoke.png", @"shifrus-settings.png", @"shifrus-filter.png",
                        @"shifrus-search.png", @"shifrus-pair.png", @"shifrus-details.png", @"shifrus-safari.png"];
    NSString *test=[NSString stringWithFormat:@"(()=>{const visible=id=>!!el(id)&&el(id).getBoundingClientRect().width>0;return %@})()", checks[page]];
    [self.web evaluateJavaScript:test completionHandler:^(id value, NSError *error) {
        if (error || ![value boolValue]) {
            if (error) {NSLog(@"Shifrus page %ld: WebKit error %ld", (long)page, (long)error.code);stopMainRunLoop();return;}
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 200*NSEC_PER_MSEC),dispatch_get_main_queue(),^{
                [self smokePage:page];
            });
            return;
        }
        if (page == 0 && !self.smokeRecovered) {
            // Exercise the real replacement path after session.js has
            // consumed the first invitation, without crashing a process.
            if (self.startURL) {stopMainRunLoop();return;}
            self.smokeRecovered = YES;
            self.smokeStarted = NO;
            [self loadPanel:YES];
            return;
        }
        if (page == 0) fprintf(stderr, "Shifrus WKWebView session recovery passed\n");
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 400*NSEC_PER_MSEC),dispatch_get_main_queue(),^{
            [self.web takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *image, NSError *problem) {
                NSBitmapImageRep *bits = image ? [NSBitmapImageRep imageRepWithData:image.TIFFRepresentation] : nil;
                NSData *png = [bits representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
                NSString *path = files[page];
                if (problem || !png || bits.pixelsWide < 300 || bits.pixelsHigh < 350 ||
                     ![png writeToFile:path options:NSDataWritingWithoutOverwriting error:NULL]) {
                    fprintf(stderr, "Shifrus WKWebView screenshot failed\n");
                    stopMainRunLoop();
                    return;
                }
                NSLog(@"Shifrus smoke passed %@", path);
                if (page + 1 == files.count) {
                    self.smokeDone = YES;
                    stopMainRunLoop();
                } else {
                    [self.web evaluateJavaScript:[actions[page] stringByAppendingString:@";void 0"]
                            completionHandler:^(id unused, NSError *clickError) {
                        if (clickError) {stopMainRunLoop();return;}
                        [self smokePage:page+1];
                    }];
                }
            }];
        });
    }];
}
@end

static void prepareNativeUI(void) {
    atomic_store(&gStopRequested, false);
    gQuitRequest = dispatch_semaphore_create(0);
}

static void waitForQuitRequest(void) {
    dispatch_semaphore_wait(gQuitRequest, DISPATCH_TIME_FOREVER);
}

static int nativeTrayReady(void) {return atomic_load(&gTrayReady) ? 1 : 0;}

static int runNativeWebView(uintptr_t source, int tray, int smoke) {
    @autoreleasepool {
        NSApplication *app = NSApplication.sharedApplication;
        [app setActivationPolicy:tray ? NSApplicationActivationPolicyAccessory : NSApplicationActivationPolicyRegular];
        app.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
        NSMenu *bar = [NSMenu new];
        NSMenuItem *appItem = [NSMenuItem new];
        [bar addItem:appItem];
        NSMenu *menu = [NSMenu new];
        appItem.submenu = menu;
        [menu addItemWithTitle:prefersRussian()?@"Закрыть окно":@"Close Window"
                    action:@selector(performClose:) keyEquivalent:@"w"];
        [menu addItemWithTitle:prefersRussian()?@"Скрыть Shifrus":@"Hide Shifrus"
                    action:@selector(hide:) keyEquivalent:@"h"];
        [menu addItem:[NSMenuItem separatorItem]];
        [menu addItemWithTitle:prefersRussian()?@"Выйти из Shifrus":@"Quit Shifrus"
                    action:@selector(terminate:) keyEquivalent:@"q"];
        NSMenuItem *editItem = [NSMenuItem new];
        [bar addItem:editItem];
        NSMenu *edit = [[NSMenu alloc] initWithTitle:prefersRussian()?@"Правка":@"Edit"];
        editItem.submenu = edit;
        [edit addItemWithTitle:prefersRussian()?@"Отменить":@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
        [edit addItemWithTitle:prefersRussian()?@"Вырезать":@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
        [edit addItemWithTitle:prefersRussian()?@"Скопировать":@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
        [edit addItemWithTitle:prefersRussian()?@"Вставить":@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
        [edit addItemWithTitle:prefersRussian()?@"Выбрать всё":@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
        app.mainMenu = bar;

        NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskFullSizeContentView;
        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,380,500+titleHeight)
                      styleMask:style backing:NSBackingStoreBuffered defer:NO];
        window.releasedWhenClosed = NO;
        window.title = @"Shifrus";
        window.titleVisibility = NSWindowTitleHidden;
        window.titlebarSeparatorStyle = NSTitlebarSeparatorStyleNone;
        window.movableByWindowBackground = NO;
        window.hasShadow = YES;
        ShifrusTitleStrip *strip = [[ShifrusTitleStrip alloc] initWithFrame:NSMakeRect(0,500,380,titleHeight)];
        strip.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin;
        [window.contentView addSubview:strip];
        window.titlebarAppearsTransparent = YES;
        window.backgroundColor = [NSColor colorWithSRGBRed:13.0/255 green:13.0/255 blue:15.0/255 alpha:1];
        [window center];
        owner = [AppWindowDelegate new];
        owner.window = window;
        owner.source = source;
        owner.requestedTray = tray != 0;
        owner.smoke = smoke != 0;
        window.delegate = owner;
        app.delegate = owner;

        if (!atomic_load(&gStopRequested)) {
            gRunning = YES;
            [app run];
            gRunning = NO;
        }
        int status = smoke && !owner.smokeDone ? 1 : 0;
        [NSDistributedNotificationCenter.defaultCenter removeObserver:owner];
        if (owner.status) [NSStatusBar.systemStatusBar removeStatusItem:owner.status];
        atomic_store(&gTrayReady, false);
        owner.source = 0;
        [owner discardRenderer];
        window.delegate = nil;
        app.delegate = nil;
        owner = nil;
        return status;
    }
}

static void showNativePanel(void) {
    dispatch_async(dispatch_get_main_queue(), ^{ [owner showPanel:nil]; });
}

static void notifyNativeInstance(void) {
    @autoreleasepool {
        [NSDistributedNotificationCenter.defaultCenter postNotificationName:activationName object:nil
                                               userInfo:nil deliverImmediately:YES];
    }
}

static void cancelNativeQuit(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        owner.closing = NO;
        [owner showPanel:nil];
    });
}

static int confirmNativeExit(void) {
    __block int approved = 0;
    void (^ask)(void) = ^{
        if (!gRunning) return;
        NSAlert *alert = [NSAlert new];
        alert.alertStyle = NSAlertStyleWarning;
        alert.messageText = prefersRussian()?@"Не все настройки удалось вернуть":@"Some settings could not be restored";
        alert.informativeText = prefersRussian()?@"Оставьте Shifrus открытым, чтобы повторить попытку. При выходе часть изменений сохранится.":@"Keep Shifrus open to retry. Some changes will remain in place if you quit now.";
        [alert addButtonWithTitle:prefersRussian()?@"Остаться":@"Stay Open"];
        [alert addButtonWithTitle:prefersRussian()?@"Всё равно выйти":@"Quit Anyway"];
        [NSApp activateIgnoringOtherApps:YES];
        approved = [alert runModal] == NSAlertSecondButtonReturn;
    };
    if (NSThread.isMainThread) ask();
    else dispatch_sync(dispatch_get_main_queue(), ask);
    return approved;
}

static void stopNativeWebView(void) {
    atomic_store(&gStopRequested,true);
    dispatch_semaphore_signal(gQuitRequest);
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gRunning) stopMainRunLoop();
    });
}
*/
import "C"

import (
	"context"
	"log"
	"runtime"
	"runtime/cgo"
)

func init() {
	shieldStatusChanged = func(mode int) { C.setShieldMode(C.int(mode)) }
	// Cocoa must be entered on the process's original main thread.
	runtime.LockOSThread()
}

func notifyMacInstance()  { C.notifyNativeInstance() }
func showMacPanel()       { C.showNativePanel() }
func trayAvailable() bool { return C.nativeTrayReady() != 0 }

func confirmExitFailure(_ string) bool {
	return !smokeUI && C.confirmNativeExit() != 0
}

func runUI(ctx context.Context, cancel context.CancelFunc, state *appState, url, _ string) {
	C.prepareNativeUI()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			C.waitForQuitRequest()
			if ctx.Err() != nil {
				return
			}
			if !smokeUI && state.quitProtection != nil && !state.quitProtection(ctx) {
				C.cancelNativeQuit()
				continue
			}
			cancel()
			return
		}
	}()
	go func() {
		<-ctx.Done()
		C.stopNativeWebView()
	}()

	// Issue nothing while the panel is idle in the menu bar. Only a Handle
	// crosses into AppKit, and its lifetime ends after delegate teardown.
	source := cgo.NewHandle(&macPanelSource{ctx: ctx, access: state.panel, origin: url})
	tray, smoke := C.int(0), C.int(0)
	if state.startInTray {
		tray = 1
	}
	if smokeUI {
		smoke = 1
	}
	result := C.runNativeWebView(C.uintptr_t(source), tray, smoke)
	source.Delete()
	cancel()
	<-done
	if result != 0 {
		log.Fatalf("native Shifrus panel failed (status %d)", int(result))
	}
}
