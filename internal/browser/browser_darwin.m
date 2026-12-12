//go:build darwin

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include "_cgo_export.h"

// Each Browser view is a WKWebView added above the Wails webview in the window's content view.
// It has its own configuration with no user scripts or script message handlers, so pages cannot
// reach the Wails bridge. Every view shares one non-persistent data store, which macOS discards
// when the app quits. The file uses manual reference counting, like the rest of the app.

// WebKit exposes programmatic control of its local inspector through private selectors on macOS.
@protocol OrchestraWebInspector <NSObject>
- (BOOL)isVisible;
- (void)show;
- (void)close;
@end

@interface WKWebView (OrchestraInspector)
- (id<OrchestraWebInspector>)_inspector;
@end

@interface OrchestraBrowser : NSObject <WKNavigationDelegate, WKUIDelegate>
@property(nonatomic, copy) NSString *identifier;
@property(nonatomic, retain) WKWebView *webView;
@end

static NSMutableDictionary<NSString *, OrchestraBrowser *> *browsers;
static WKWebsiteDataStore *dataStore;
static NSArray<NSString *> *observedKeys;

static const char *text(NSString *value) { return value ? value.UTF8String : ""; }

static BOOL isWebScheme(NSString *scheme) {
  scheme = scheme.lowercaseString;
  return [scheme isEqualToString:@"http"] || [scheme isEqualToString:@"https"];
}

// The app's own webview, which takes keyboard focus back when a Browser view is hidden.
static NSView *appWebView(NSView *host) {
  for (NSView *view in host.subviews) {
    if (![view isKindOfClass:WKWebView.class]) continue;
    BOOL ours = NO;
    for (OrchestraBrowser *b in browsers.allValues) ours = ours || b.webView == view;
    if (!ours) return view;
  }
  return nil;
}

// The window's content view holds the Wails webview and, above it, the Browser views.
static NSView *hostView(void) {
  for (NSWindow *window in NSApp.windows)
    if (appWebView(window.contentView)) return window.contentView;
  return nil;
}

static NSRect frameFor(NSView *host, double x, double y, double w, double h) {
  w = MAX(w, 0);
  h = MAX(h, 0);
  if (host.isFlipped) return NSMakeRect(x, y, w, h);
  return NSMakeRect(x, NSHeight(host.bounds) - y - h, w, h);
}

@implementation OrchestraBrowser

- (instancetype)initWithIdentifier:(NSString *)identifier {
  self = [super init];
  if (!self) return nil;
  self.identifier = identifier;
  WKWebViewConfiguration *config = [[WKWebViewConfiguration alloc] init];
  if ([config.preferences respondsToSelector:@selector(_setDeveloperExtrasEnabled:)])
    [config.preferences setValue:@YES forKey:@"developerExtrasEnabled"];
  config.websiteDataStore = dataStore;
  config.preferences.javaScriptCanOpenWindowsAutomatically = NO;
  WKWebView *view = [[WKWebView alloc] initWithFrame:NSZeroRect configuration:config];
  [config release];
  view.navigationDelegate = self;
  view.UIDelegate = self;
  view.allowsBackForwardNavigationGestures = YES;
  view.allowsMagnification = YES;
  // Keep the top-left corner and size while the window is resized live; the frontend then sends
  // the exact frame.
  view.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
  view.hidden = YES;
  for (NSString *key in observedKeys) [view addObserver:self forKeyPath:key options:0 context:NULL];
  self.webView = view;
  [view release];
  return self;
}

- (void)destroy {
  WKWebView *view = self.webView;
  if (!view) return;
  for (NSString *key in observedKeys) [view removeObserver:self forKeyPath:key];
  [view stopLoading];
  view.navigationDelegate = nil;
  view.UIDelegate = nil;
  [self releaseFocus];
  [view removeFromSuperview];
  self.webView = nil;
}

- (void)dealloc {
  [self destroy];
  [_identifier release];
  [super dealloc];
}

// Moves keyboard focus back to the app before the view is hidden or removed.
- (void)releaseFocus {
  NSWindow *window = self.webView.window;
  NSResponder *responder = window.firstResponder;
  if ([responder isKindOfClass:NSView.class] && [(NSView *)responder isDescendantOf:self.webView]) {
    NSView *app = appWebView(self.webView.superview);
    [window makeFirstResponder:app];
  }
}

- (void)emit:(const char *)kind url:(NSString *)url message:(NSString *)message {
  WKWebView *view = self.webView;
  if (!view) return;
  orchestraBrowserEvent((char *)text(self.identifier), (char *)kind, (char *)text(url ?: view.URL.absoluteString),
                        (char *)text(view.title), (char *)text(message), view.isLoading, view.canGoBack,
                        view.canGoForward, view.estimatedProgress);
}

- (void)observeValueForKeyPath:(NSString *)keyPath
                      ofObject:(id)object
                        change:(NSDictionary *)change
                       context:(void *)context {
  [self emit:"state" url:nil message:nil];
}

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationAction:(WKNavigationAction *)action
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
  NSURL *url = action.request.URL;
  NSString *scheme = url.scheme.lowercaseString;
  BOOL main = action.targetFrame == nil || action.targetFrame.isMainFrame;
  if (isWebScheme(scheme) || [url.absoluteString isEqualToString:@"about:blank"] ||
      (!main && ([scheme isEqualToString:@"about"] || [scheme isEqualToString:@"data"] ||
                 [scheme isEqualToString:@"blob"]))) {
    // Command-click opens the link in a new Browser view, as in other browsers.
    if (main && action.navigationType == WKNavigationTypeLinkActivated &&
        (action.modifierFlags & NSEventModifierFlagCommand) && isWebScheme(scheme)) {
      [self emit:"popup" url:url.absoluteString message:nil];
      decisionHandler(WKNavigationActionPolicyCancel);
      return;
    }
    decisionHandler(WKNavigationActionPolicyAllow);
    return;
  }
  if (main) [self emit:"unsupported" url:url.absoluteString message:nil];
  decisionHandler(WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)webView
    decidePolicyForNavigationResponse:(WKNavigationResponse *)response
                      decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
  if (response.isForMainFrame && !response.canShowMIMEType) {
    [self emit:"download" url:response.response.URL.absoluteString message:nil];
    decisionHandler(WKNavigationResponsePolicyCancel);
    return;
  }
  decisionHandler(WKNavigationResponsePolicyAllow);
}

- (void)failed:(NSError *)error {
  // Stopping, a new navigation and cancelled downloads interrupt loads without failing them.
  if ([error.domain isEqualToString:NSURLErrorDomain] && error.code == NSURLErrorCancelled) return;
  if ([error.domain isEqualToString:@"WebKitErrorDomain"] && (error.code == 102 || error.code == 204)) return;
  NSString *url = [error.userInfo[NSURLErrorFailingURLErrorKey] absoluteString] ?: self.webView.URL.absoluteString;
  [self emit:"error" url:url message:error.localizedDescription];
}

- (void)webView:(WKWebView *)webView
    didFailProvisionalNavigation:(WKNavigation *)navigation
                       withError:(NSError *)error {
  [self failed:error];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
  [self failed:error];
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
  [self emit:"state" url:nil message:nil];
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
  [self emit:"state" url:nil message:nil];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
  [self emit:"state" url:nil message:nil];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)webView {
  [self emit:"error" url:nil message:@"The page stopped unexpectedly."];
}

// Pages never get a second window. HTTP(S) popups become new Browser views; the opener
// relationship is not kept, so sign-in popups that report back to their opener do not complete.
- (WKWebView *)webView:(WKWebView *)webView
    createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
               forNavigationAction:(WKNavigationAction *)action
                    windowFeatures:(WKWindowFeatures *)features {
  NSURL *url = action.request.URL;
  if (isWebScheme(url.scheme))
    [self emit:"popup" url:url.absoluteString message:nil];
  else if (url.absoluteString.length && ![url.absoluteString isEqualToString:@"about:blank"])
    [self emit:"unsupported" url:url.absoluteString message:nil];
  return nil;
}

- (void)webView:(WKWebView *)webView
    runJavaScriptAlertPanelWithMessage:(NSString *)message
                      initiatedByFrame:(WKFrameInfo *)frame
                     completionHandler:(void (^)(void))completionHandler {
  NSAlert *alert = [[NSAlert alloc] init];
  alert.messageText = frame.request.URL.host ?: @"This page says";
  alert.informativeText = message;
  [alert addButtonWithTitle:@"OK"];
  [alert beginSheetModalForWindow:webView.window
                completionHandler:^(NSModalResponse response) {
                  completionHandler();
                }];
  [alert release];
}

- (void)webView:(WKWebView *)webView
    runJavaScriptConfirmPanelWithMessage:(NSString *)message
                        initiatedByFrame:(WKFrameInfo *)frame
                       completionHandler:(void (^)(BOOL))completionHandler {
  NSAlert *alert = [[NSAlert alloc] init];
  alert.messageText = frame.request.URL.host ?: @"This page says";
  alert.informativeText = message;
  [alert addButtonWithTitle:@"OK"];
  [alert addButtonWithTitle:@"Cancel"];
  [alert beginSheetModalForWindow:webView.window
                completionHandler:^(NSModalResponse response) {
                  completionHandler(response == NSAlertFirstButtonReturn);
                }];
  [alert release];
}

@end

static void setup(void) {
  if (browsers) return;
  browsers = [[NSMutableDictionary alloc] init];
  dataStore = [[WKWebsiteDataStore nonPersistentDataStore] retain];
  observedKeys = [@[ @"title", @"URL", @"loading", @"canGoBack", @"canGoForward", @"estimatedProgress" ] retain];
}

static void load(WKWebView *view, NSString *address) {
  NSURL *url = [NSURL URLWithString:address];
  if (url && isWebScheme(url.scheme)) [view loadRequest:[NSURLRequest requestWithURL:url]];
}

void orchestraBrowserShow(char *cid, char *curl, double x, double y, double w, double h) {
  NSString *identifier = [NSString stringWithUTF8String:cid];
  NSString *address = [NSString stringWithUTF8String:curl];
  dispatch_async(dispatch_get_main_queue(), ^{
    setup();
    NSView *host = hostView();
    if (!host) return;
    OrchestraBrowser *b = browsers[identifier];
    if (!b) {
      b = [[OrchestraBrowser alloc] initWithIdentifier:identifier];
      browsers[identifier] = b;
      [b release];
      [host addSubview:b.webView positioned:NSWindowAbove relativeTo:nil];
      if (address.length) load(b.webView, address);
      [b emit:"state" url:nil message:nil];
    }
    b.webView.frame = frameFor(host, x, y, w, h);
    b.webView.hidden = NO;
  });
}

void orchestraBrowserHide(char *cid) {
  NSString *identifier = [NSString stringWithUTF8String:cid];
  dispatch_async(dispatch_get_main_queue(), ^{
    OrchestraBrowser *b = browsers[identifier];
    if (!b || b.webView.hidden) return;
    [b releaseFocus];
    b.webView.hidden = YES;
  });
}

void orchestraBrowserClose(char *cid) {
  NSString *identifier = [NSString stringWithUTF8String:cid];
  dispatch_async(dispatch_get_main_queue(), ^{
    OrchestraBrowser *b = browsers[identifier];
    if (!b) return;
    [b destroy];
    [browsers removeObjectForKey:identifier];
  });
}

void orchestraBrowserCommand(char *cid, char *ccommand, char *curl) {
  NSString *identifier = [NSString stringWithUTF8String:cid];
  NSString *command = [NSString stringWithUTF8String:ccommand];
  NSString *address = [NSString stringWithUTF8String:curl];
  dispatch_async(dispatch_get_main_queue(), ^{
    WKWebView *view = browsers[identifier].webView;
    if (!view) return;
    if ([command isEqualToString:@"navigate"])
      load(view, address);
    else if ([command isEqualToString:@"back"])
      [view goBack];
    else if ([command isEqualToString:@"forward"])
      [view goForward];
    else if ([command isEqualToString:@"reload"] && view.URL)
      [view reload];
    else if ([command isEqualToString:@"stop"])
      [view stopLoading];
    else if ([command isEqualToString:@"toggleDevTools"] && [view respondsToSelector:@selector(_inspector)]) {
      id<OrchestraWebInspector> inspector = [view _inspector];
      if (![inspector respondsToSelector:@selector(isVisible)] || ![inspector respondsToSelector:@selector(show)] ||
          ![inspector respondsToSelector:@selector(close)]) return;
      if ([inspector isVisible])
        [inspector close];
      else
        [inspector show];
    } else if ([command isEqualToString:@"focus"] && !view.hidden)
      [view.window makeFirstResponder:view];
  });
}
