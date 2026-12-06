#import <AppKit/AppKit.h>

void orchestraSetDockBadge(const char *label) {
    // Copy before returning to Go, which frees the C string.
    NSString *text = label[0] ? [[NSString alloc] initWithUTF8String:label] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        [[NSApp dockTile] setBadgeLabel:text];
        [text release];
    });
}
