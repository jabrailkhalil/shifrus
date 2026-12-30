// Safari requests the packaged rules. No website access, shared container,
// network connection or application process is needed.
#import <Foundation/Foundation.h>

@interface ShifrusRules : NSObject <NSExtensionRequestHandling>
@end
@implementation ShifrusRules
- (void)beginRequestWithExtensionContext:(NSExtensionContext *)context {
    NSURL *url = [[NSBundle bundleForClass:self.class] URLForResource:@"blockerList" withExtension:@"json"];
    NSItemProvider *provider = url ? [[NSItemProvider alloc] initWithContentsOfURL:url] : nil;
    if (!provider) {
        [context cancelRequestWithError:[NSError errorWithDomain:NSCocoaErrorDomain
            code:NSFileReadNoSuchFileError userInfo:nil]];
        return;
    }
    NSExtensionItem *item = [NSExtensionItem new];
    item.attachments = @[provider];
    [context completeRequestReturningItems:@[item] completionHandler:nil];
}
@end
