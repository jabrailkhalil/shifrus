// Disposable CI only. Ask the platform compiler to parse the installed
// payload, without changing Safari settings or visiting any website.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

int main(int argc, const char *argv[]) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        if (argc != 2) return 2;
        NSString *json = [NSString stringWithContentsOfFile:[NSString stringWithUTF8String:argv[1]]
                                                  encoding:NSUTF8StringEncoding error:nil];
        if (!json.length) return 3;
        WKContentRuleListStore *store = [WKContentRuleListStore defaultStore];
        NSString *name = NSUUID.UUID.UUIDString;
        __block int result = -1;
        [store compileContentRuleListForIdentifier:name encodedContentRuleList:json
                       completionHandler:^(WKContentRuleList *list, NSError *error) {
            if (error || !list) { NSLog(@"WebKit failed: %@", error); result = 4; return; }
            [store removeContentRuleListForIdentifier:name completionHandler:^(NSError *problem) {
                result = problem ? 5 : 0;
            }];
        }];
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:120];
        while (result == -1 && deadline.timeIntervalSinceNow > 0) {
            [NSRunLoop.mainRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
        }
        if (!result) NSLog(@"WebKit compiled %lu bytes", (unsigned long)json.length);
        return result == -1 ? 6 : result;
    }
}
