#import <AppKit/AppKit.h>
#import <PDFKit/PDFKit.h>
#import <WebKit/WebKit.h>

// Loads the slides one at a time into an offscreen web view and appends each printed page.
@interface OrchestraDeckPrinter : NSObject <WKNavigationDelegate>
@property(nonatomic, copy) NSArray<NSString *> *pages;
@property(nonatomic) NSRect rect;
@property(nonatomic) NSUInteger index;
@property(nonatomic, strong) WKWebView *view;
@property(nonatomic, strong) PDFDocument *document;
@property(nonatomic, copy) void (^finish)(NSString *error);
@end

@implementation OrchestraDeckPrinter
- (void)start {
    self.document = [[PDFDocument alloc] init];
    self.view = [[WKWebView alloc] initWithFrame:self.rect configuration:[[WKWebViewConfiguration alloc] init]];
    self.view.navigationDelegate = self;
    [self loadNext];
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
char *orchestraDeckPDF(const char **pages, int count, int width, int height, const char *path) {
    NSMutableArray<NSString *> *list = [NSMutableArray arrayWithCapacity:count];
    for (int i = 0; i < count; i++) [list addObject:[NSString stringWithUTF8String:pages[i]] ?: @""];
    NSString *target = [NSString stringWithUTF8String:path];
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    __block NSString *failure = nil;
    __block OrchestraDeckPrinter *printer = nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        printer = [[OrchestraDeckPrinter alloc] init];
        printer.pages = list;
        printer.rect = NSMakeRect(0, 0, width, height);
        __block BOOL finished = NO;
        printer.finish = ^(NSString *error) {
            if (finished) return;
            finished = YES;
            if (!error && ![printer.document writeToFile:target]) error = @"The PDF could not be saved.";
            failure = error;
            printer.view.navigationDelegate = nil;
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
