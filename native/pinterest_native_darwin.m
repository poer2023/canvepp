//go:build darwin && cgo

#import <WebKit/WebKit.h>
#include <stdint.h>
#include <string.h>

extern int canveppPinterestAllow(uintptr_t, const char *, const char *, int, int);
extern void canveppPinterestEvent(uintptr_t, const char *, const char *, int, int);

@interface CanveppPinterest : NSObject <WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler> {
@public
    uintptr_t token;
    WKWebView *view;
}
@end

@implementation CanveppPinterest
- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if (token && message.frameInfo.isMainFrame && [message.body isKindOfClass:[NSString class]]) {
        const char *from = view.URL.absoluteString.UTF8String ?: "";
        canveppPinterestAllow(token, from, [message.body UTF8String], 1, 0);
    }
}

- (int)allow:(WKNavigationAction *)action popup:(BOOL)popup {
    if (!token) return 0;
    const char *from = view.URL.absoluteString.UTF8String ?: "";
    const char *to = action.request.URL.absoluteString.UTF8String ?: "";
    BOOL link = action.navigationType == WKNavigationTypeLinkActivated;
    return canveppPinterestAllow(token, from, to, link, popup);
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action
   decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    if (!action.targetFrame) {
        // The UI delegate handles new windows once, including script popups.
        decide(WKNavigationActionPolicyAllow);
        return;
    }
    if (!action.targetFrame.isMainFrame) {
        NSString *scheme = action.request.URL.scheme.lowercaseString;
        BOOL safe = [scheme isEqualToString:@"https"] || [scheme isEqualToString:@"about"];
        decide(safe ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
        return;
    }
    decide([self allow:action popup:NO] ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)config
    forNavigationAction:(WKNavigationAction *)action windowFeatures:(WKWindowFeatures *)features {
    if ([self allow:action popup:YES])
        [webView loadRequest:action.request];
    return nil;
}

- (void)publish {
    if (token) canveppPinterestEvent(token, "navigation", view.URL.absoluteString.UTF8String ?: "",
        view.canGoBack, view.canGoForward);
}
- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation { [self publish]; }
- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation { [self publish]; }
- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (token && error.code != NSURLErrorCancelled) canveppPinterestEvent(token, "load-error", "", 0, 0);
}
- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    [self webView:webView didFailNavigation:navigation withError:error];
}
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)webView {
    if (token) canveppPinterestEvent(token, "load-error", "", 0, 0);
}
@end

uintptr_t canveppNewPinterest(uintptr_t token, const char *script, int persistent) {
    @autoreleasepool {
        CanveppPinterest *host = [CanveppPinterest new];
        host->token = token;
        WKWebViewConfiguration *config = [WKWebViewConfiguration new];
        config.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
        if (persistent) {
            if (@available(macOS 14, *)) {
                NSUUID *identifier = [[NSUUID alloc] initWithUUIDString:@"0daaea65-2747-8a4e-8a7c-3b820c5b0242"];
                config.websiteDataStore = [WKWebsiteDataStore dataStoreForIdentifier:identifier];
                [identifier release];
            } else {
                config.websiteDataStore = WKWebsiteDataStore.defaultDataStore;
            }
        }
        WKContentWorld *world = [WKContentWorld worldWithName:@"CanveppPinterestImport"];
        [config.userContentController addScriptMessageHandler:host contentWorld:world name:@"canveppImport"];
        WKUserScript *user = [[WKUserScript alloc] initWithSource:[NSString stringWithUTF8String:script]
            injectionTime:WKUserScriptInjectionTimeAtDocumentEnd forMainFrameOnly:YES inContentWorld:world];
        [config.userContentController addUserScript:user];
        [user release];
        host->view = [[WKWebView alloc] initWithFrame:NSZeroRect configuration:config];
        [config release];
        host->view.navigationDelegate = host;
        host->view.UIDelegate = host;
        host->view.allowsBackForwardNavigationGestures = YES;
        host->view.allowsMagnification = YES;
        return (uintptr_t)host;
    }
}

uintptr_t canveppPinterestView(uintptr_t raw) { return (uintptr_t)((CanveppPinterest *)raw)->view; }

void canveppPinterestCommand(uintptr_t raw, const char *name, const char *arg) {
    CanveppPinterest *host = (CanveppPinterest *)raw;
    WKWebView *view = host->view;
    if (!strcmp(name, "load")) {
        NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:arg]];
        if (url && ![url isEqual:view.URL]) [view loadRequest:[NSURLRequest requestWithURL:url]];
    } else if (!strcmp(name, "back")) {
        [view goBack];
    } else if (!strcmp(name, "forward")) {
        [view goForward];
    } else if (!strcmp(name, "reload")) {
        [view reload];
    } else if (!strcmp(name, "read-pin")) {
        [view evaluateJavaScript:@"JSON.stringify({image:document.querySelector('meta[property=\"og:image\"]')?.content||'',pin:location.href,name:document.querySelector('meta[property=\"og:title\"]')?.content||document.title})"
            completionHandler:^(id value, NSError *error) {
                if (host->token) canveppPinterestEvent(host->token, "pin",
                    [value isKindOfClass:[NSString class]] ? [value UTF8String] : "", 0, 0);
            }];
    }
}

void canveppClosePinterest(uintptr_t raw) {
    CanveppPinterest *host = (CanveppPinterest *)raw;
    host->token = 0;
    [host->view.configuration.userContentController removeScriptMessageHandlerForName:@"canveppImport"
        contentWorld:[WKContentWorld worldWithName:@"CanveppPinterestImport"]];
    host->view.navigationDelegate = nil;
    host->view.UIDelegate = nil;
    [host->view stopLoading];
    [host->view release];
    host->view = nil;
    [host release];
}
