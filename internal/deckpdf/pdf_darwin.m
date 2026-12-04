#import <AppKit/AppKit.h>
#import <PDFKit/PDFKit.h>
#import <WebKit/WebKit.h>

// Loads the slides one at a time into an offscreen web view and appends each printed page, or,
// with an image folder, saves each slide there as slide-N.png at twice its size.
@interface OrchestraDeckPrinter : NSObject <WKNavigationDelegate>
@property(nonatomic, copy) NSArray<NSString *> *pages;
@property(nonatomic) NSRect rect;
@property(nonatomic) NSUInteger index;
@property(nonatomic, copy) NSString *imageFolder;
@property(nonatomic, strong) NSWindow *window;
@property(nonatomic, strong) WKWebView *view;
@property(nonatomic, strong) PDFDocument *document;
@property(nonatomic, copy) void (^finish)(NSString *error);
@end

@implementation OrchestraDeckPrinter
- (void)start {
    self.document = [[PDFDocument alloc] init];
    self.view = [[WKWebView alloc] initWithFrame:self.rect configuration:[[WKWebViewConfiguration alloc] init]];
    self.view.navigationDelegate = self;
    if (self.imageFolder) {
        // WebKit draws snapshots only for a view in a window, so it gets one off screen.
        self.window = [[NSWindow alloc] initWithContentRect:NSOffsetRect(self.rect, -20000, -20000)
                                                  styleMask:NSWindowStyleMaskBorderless
                                                    backing:NSBackingStoreBuffered
                                                      defer:NO];
        self.window.releasedWhenClosed = NO;
        self.window.contentView = self.view;
    }
    [self loadNext];
}
- (void)snapshot:(WKWebView *)webView {
    WKSnapshotConfiguration *configuration = [[WKSnapshotConfiguration alloc] init];
    configuration.rect = self.rect;
    configuration.snapshotWidth = @(self.rect.size.width * 2);
    [webView takeSnapshotWithConfiguration:configuration
                         completionHandler:^(NSImage *image, NSError *error) {
                             CGImageRef picture = [image CGImageForProposedRect:NULL context:nil hints:nil];
                             NSData *png = picture ? [[[NSBitmapImageRep alloc] initWithCGImage:picture]
                                                         representationUsingType:NSBitmapImageFileTypePNG
                                                                      properties:@{}]
                                                   : nil;
                             NSString *name = [NSString stringWithFormat:@"slide-%lu.png", (unsigned long)self.index + 1];
                             if (!png || ![png writeToFile:[self.imageFolder stringByAppendingPathComponent:name] atomically:YES]) {
                                 self.finish(error.localizedDescription ?: @"A slide could not be drawn.");
                                 return;
                             }
                             self.index++;
                             [self loadNext];
                         }];
}
- (void)loadNext {
    if (self.index == self.pages.count) {
        self.view.navigationDelegate = nil;
        self.finish(nil);
        return;
    }
    [self.view loadHTMLString:self.pages[self.index] baseURL:nil];
}
- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    // Give web fonts and slide scripts a moment to settle before printing.
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        if (self.imageFolder) {
            [self snapshot:webView];
            return;
        }
        WKPDFConfiguration *configuration = [[WKPDFConfiguration alloc] init];
        configuration.rect = self.rect;
        [webView createPDFWithConfiguration:configuration
                          completionHandler:^(NSData *data, NSError *error) {
                              PDFDocument *slide = data ? [[PDFDocument alloc] initWithData:data] : nil;
                              if (!slide || slide.pageCount == 0) {
                                  self.finish(error.localizedDescription ?: @"A slide could not be printed.");
                                  return;
                              }
                              [self.document insertPage:[slide pageAtIndex:0] atIndex:self.document.pageCount];
                              self.index++;
                              [self loadNext];
                          }];
    });
}
- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.finish(error.localizedDescription);
}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.finish(error.localizedDescription);
}
@end

// Runs on a Go thread and waits while the main queue prints. Returns NULL or an error to free.
// A folder saves slide images there instead of a PDF at path.
static char *orchestraDeck(const char **pages, int count, int width, int height, const char *path, const char *folder) {
    NSMutableArray<NSString *> *list = [NSMutableArray arrayWithCapacity:count];
    for (int i = 0; i < count; i++) [list addObject:[NSString stringWithUTF8String:pages[i]] ?: @""];
    NSString *target = path ? [NSString stringWithUTF8String:path] : nil;
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    __block NSString *failure = nil;
    __block OrchestraDeckPrinter *printer = nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        printer = [[OrchestraDeckPrinter alloc] init];
        printer.pages = list;
        printer.rect = NSMakeRect(0, 0, width, height);
        if (folder) printer.imageFolder = [NSString stringWithUTF8String:folder];
        __block BOOL finished = NO;
        printer.finish = ^(NSString *error) {
            if (finished) return;
            finished = YES;
            if (!error && !folder && ![printer.document writeToFile:target]) error = @"The PDF could not be saved.";
            failure = error;
            printer.view.navigationDelegate = nil;
            [printer.window close];
            printer.finish = nil;
            printer = nil;
            dispatch_semaphore_signal(done);
        };
        [printer start];
    });
    if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(180 * NSEC_PER_SEC))) != 0)
        return strdup("Printing the deck took too long.");
    return failure ? strdup(failure.UTF8String) : NULL;
}
char *orchestraDeckPDF(const char **pages, int count, int width, int height, const char *path) {
    return orchestraDeck(pages, count, width, height, path, NULL);
}
char *orchestraDeckImages(const char **pages, int count, int width, int height, const char *folder) {
    return orchestraDeck(pages, count, width, height, NULL, folder);
}

// Loads the document in an offscreen window, since WebKit prints blank pages without one, then
// prints it to a PDF file through the print system so the text breaks across pages.
@interface OrchestraDocumentPrinter : NSObject <WKNavigationDelegate>
@property(nonatomic, strong) NSWindow *window;
@property(nonatomic, strong) WKWebView *view;
@property(nonatomic, copy) NSString *path;
@property(nonatomic, copy) void (^finish)(NSString *error);
@end

@implementation OrchestraDocumentPrinter
- (void)start:(NSString *)html {
    NSRect rect = NSMakeRect(-10000, -10000, 794, 1123);
    self.window = [[NSWindow alloc] initWithContentRect:rect
                                              styleMask:NSWindowStyleMaskBorderless
                                                backing:NSBackingStoreBuffered
                                                  defer:NO];
    self.window.releasedWhenClosed = NO;
    self.view = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, rect.size.width, rect.size.height)
                                   configuration:[[WKWebViewConfiguration alloc] init]];
    self.view.navigationDelegate = self;
    self.window.contentView = self.view;
    [self.view loadHTMLString:html baseURL:nil];
}
- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(0.4 * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
        NSPrintInfo *info = [[NSPrintInfo alloc] initWithDictionary:@{
            NSPrintJobDisposition : NSPrintSaveJob,
            NSPrintJobSavingURL : [NSURL fileURLWithPath:self.path],
        }];
        info.paperSize = NSMakeSize(595, 842);
        info.topMargin = info.bottomMargin = 54;
        info.leftMargin = info.rightMargin = 54;
        info.horizontalPagination = NSPrintingPaginationModeFit;
        info.verticalPagination = NSPrintingPaginationModeAutomatic;
        info.verticallyCentered = NO;
        NSPrintOperation *operation = [webView printOperationWithPrintInfo:info];
        operation.showsPrintPanel = NO;
        operation.showsProgressPanel = NO;
        operation.view.frame = webView.bounds;
        [operation runOperationModalForWindow:self.window
                                     delegate:self
                               didRunSelector:@selector(printOperationDidRun:success:contextInfo:)
                                  contextInfo:NULL];
    });
}
- (void)printOperationDidRun:(NSPrintOperation *)operation success:(BOOL)success contextInfo:(void *)contextInfo {
    self.finish(success ? nil : @"The document could not be printed.");
}
- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.finish(error.localizedDescription);
}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    self.finish(error.localizedDescription);
}
@end

char *orchestraDocumentPDF(const char *html, const char *path) {
    NSString *page = [NSString stringWithUTF8String:html] ?: @"";
    NSString *target = [NSString stringWithUTF8String:path];
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    __block NSString *failure = nil;
    __block OrchestraDocumentPrinter *printer = nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        printer = [[OrchestraDocumentPrinter alloc] init];
        printer.path = target;
        __block BOOL finished = NO;
        printer.finish = ^(NSString *error) {
            if (finished) return;
            finished = YES;
            if (!error && ![[NSFileManager defaultManager] fileExistsAtPath:target]) error = @"The PDF could not be saved.";
            failure = error;
            // The print operation calls back from inside the printer, so it is released afterwards.
            dispatch_async(dispatch_get_main_queue(), ^{
                printer.view.navigationDelegate = nil;
                [printer.window close];
                printer.finish = nil;
                printer = nil;
                dispatch_semaphore_signal(done);
            });
        };
        [printer start:page];
    });
    if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(180 * NSEC_PER_SEC))) != 0)
        return strdup("Printing the document took too long.");
    return failure ? strdup(failure.UTF8String) : NULL;
}
