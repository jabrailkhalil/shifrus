// Disposable CI only. Ask the platform compiler to parse the installed
// payload, without changing Safari settings or visiting any website.
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

// Optional second pass with a synthetic loopback rule added to the test copy.
static BOOL exercise(WKContentRuleList *list, int port) {
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    config.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    WKWebView *web = [[WKWebView alloc] initWithFrame:NSMakeRect(0,0,500,300) configuration:config];
    for (NSString *phase in @[@"before",@"on",@"same",@"after"]) {
        if ([phase isEqual:@"on"]) [config.userContentController addContentRuleList:list];
        if ([phase isEqual:@"after"]) [config.userContentController removeContentRuleList:list];
        NSString *host = [phase isEqual:@"same"] ? @"127.0.0.1" : @"localhost";
        NSString *url = [NSString stringWithFormat:@"http://%@:%d/page/%@", host, port, phase];
        [web loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:url]]];
        NSDate *end = [NSDate dateWithTimeIntervalSinceNow:15];
        do {
            [NSRunLoop.mainRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
        // The navigation, title and loading notifications cross a process
        // boundary and can arrive in different turns of the run loop.
        } while ((web.loading || ![web.title isEqual:phase]) && end.timeIntervalSinceNow > 0);
        if (web.loading || ![web.title isEqual:phase]) {
            NSLog(@"WebKit load failed: expected %@, title %@, loading %d",phase,web.title,web.loading);
            return NO;
        }
    }
    return YES;
}

int main(int argc, const char *argv[]) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        if (argc != 2 && argc != 3) return 2;
        NSString *json = [NSString stringWithContentsOfFile:[NSString stringWithUTF8String:argv[1]]
                                                  encoding:NSUTF8StringEncoding error:NULL];
        if (!json.length) return 3;
        WKContentRuleListStore *store = [WKContentRuleListStore defaultStore];
        NSString *name = NSUUID.UUID.UUIDString;
        __block int result = -1;
        __block WKContentRuleList *compiled;
        [store compileContentRuleListForIdentifier:name encodedContentRuleList:json
                       completionHandler:^(WKContentRuleList *list, NSError *error) {
            if (error || !list) { NSLog(@"WebKit failed: %@", error); result = 4; return; }
            compiled = list;
            [store removeContentRuleListForIdentifier:name completionHandler:^(NSError *problem) {
                result = problem ? 5 : 0;
            }];
        }];
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:120];
        while (result == -1 && deadline.timeIntervalSinceNow > 0) {
            [NSRunLoop.mainRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.1]];
        }
        if (!result && argc == 3 && !exercise(compiled, atoi(argv[2]))) return 7;
        if (!result) NSLog(@"WebKit compiled %lu bytes", (unsigned long)json.length);
        return result == -1 ? 6 : result;
    }
}
