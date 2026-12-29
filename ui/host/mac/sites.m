// Code's Preview: a page this Mac serves (ui/kit/web.blood `site`). It is a site like any other to WebKit, so what holds
// it here is where it may go:
// - http and https on localhost, 127.0.0.0/8 and [::1], with no name or password in the address, and nothing else: asked
//   before every navigation of every frame, a redirect's included, and again when the answer comes;
// - no new window and no download;
// - nothing is kept or shared: a data store in memory; and no bridge to anything of ours.
#import "host.h"
#import "pages.h"

BOOL IntraIsHere(NSURL* url) {
  NSURLComponents* at = url ? [NSURLComponents componentsWithURL:url resolvingAgainstBaseURL:YES] : nil;
  NSString* scheme = at.scheme.lowercaseString;
  if (![scheme isEqualToString:@"http"] && ![scheme isEqualToString:@"https"]) return NO;
  if (at.user || at.password) return NO;
  NSString* host = url.host.lowercaseString;
  if ([host isEqualToString:@"localhost"] || [host isEqualToString:@"::1"] || [host isEqualToString:@"[::1]"]) return YES;
  NSArray<NSString*>* parts = [host componentsSeparatedByString:@"."];
  if (parts.count != 4 || ![parts[0] isEqualToString:@"127"]) return NO;
  for (NSString* p in parts) {
    if (!p.length || p.length > 3 || p.intValue > 255) return NO;
    for (NSUInteger i = 0; i < p.length; i++) if ([p characterAtIndex:i] < '0' || [p characterAtIndex:i] > '9') return NO;
  }
  return YES;
}

// The press that brings the window to the front acts in it too, as everywhere else in the window.
@interface IntraSite : WKWebView
@end
@implementation IntraSite
- (BOOL)acceptsFirstMouse:(NSEvent*)e { return YES; }
@end

// One site: a page never stands under an address that is not its own, so another address starts from an empty view.
@interface IntraSiteAt : IntraPageAt
@property(nonatomic) NSURL* url;
@property(nonatomic) BOOL came;  // the page of this load is there
@end
@implementation IntraSiteAt
@end

@implementation IntraSites

// Two fingers see it closer, as in a browser.
- (WKWebView*)site {
  WKWebView* web = [self view:IntraSite.class with:nil];
  web.allowsMagnification = YES;
  return web;
}

- (IntraPageAt*)make {
  IntraSiteAt* w = [[IntraSiteAt alloc] init];
  w.web = [self site];
  return w;
}

- (void)load:(IntraPageAt*)at from:(uint64_t)shell {
  IntraSiteAt* w = (IntraSiteAt*)at;
  size_t n = shell_site_url(shell, w.slot, NULL, 0);
  NSMutableData* said = [NSMutableData dataWithLength:n];
  if (n) shell_site_url(shell, w.slot, said.mutableBytes, n);
  NSURL* url = [NSURL URLWithString:[[NSString alloc] initWithData:said encoding:NSUTF8StringEncoding] ?: @""];
  BOOL here = IntraIsHere(url);
  if (!here || (w.url && ![w.url isEqual:url])) [self put:[self site] in:w];
  w.url = here ? url : nil;
  w.came = NO;
  if (here) [w.web loadRequest:[NSURLRequest requestWithURL:url cachePolicy:NSURLRequestReloadIgnoringLocalCacheData timeoutInterval:60]];
  else [self say:SHELL_SITE_ELSEWHERE of:w.web];
}

// Why the page of the address did not come; what a page does once it is there is not told. Never inside a step of ours.
- (void)say:(uint32_t)what of:(WKWebView*)web {
  dispatch_async(dispatch_get_main_queue(), ^{
    IntraSiteAt* w = [self of:web];
    if (!w || w.came) return;
    shell_site_says(self.owner.shell, w.slot, what);
    [self.owner step];
  });
}

- (void)webView:(WKWebView*)web didCommitNavigation:(WKNavigation*)to {
  IntraSiteAt* w = [self of:web];
  w.came = YES;
  NSURL* at = web.URL;
  if (!w || !IntraIsHere(at) || [at isEqual:w.url]) return;
  // It is there already: the address follows it, and loads nothing.
  w.url = at;
  [self tell:at of:web];
}

// Never inside a step of ours. By then it may have gone on.
- (void)tell:(NSURL*)at of:(WKWebView*)web {
  dispatch_async(dispatch_get_main_queue(), ^{
    IntraSiteAt* w = [self of:web];
    if (![w.url isEqual:at]) return;
    NSData* url = [at.absoluteString dataUsingEncoding:NSUTF8StringEncoding];
    shell_site_went(self.owner.shell, w.slot, url.bytes, url.length);
    [self.owner step];
  });
}

- (void)webView:(WKWebView*)web didFailProvisionalNavigation:(WKNavigation*)to withError:(NSError*)why {
  // One a newer load took over, or one we refused (WebKit's 102), is no answer that is missing.
  BOOL ours = [why.domain isEqualToString:NSURLErrorDomain] ? why.code == NSURLErrorCancelled : why.code == 102;
  if (!ours) [self say:SHELL_SITE_SILENT of:web];
}

- (void)webView:(WKWebView*)web
    decidePolicyForNavigationAction:(WKNavigationAction*)to
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
  BOOL here = IntraIsHere(to.request.URL);
  if (!here && to.targetFrame.isMainFrame) [self say:SHELL_SITE_ELSEWHERE of:web];
  decide(here && to.targetFrame && !to.shouldPerformDownload ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView*)web
    decidePolicyForNavigationResponse:(WKNavigationResponse*)from
                      decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
  BOOL shows = IntraIsHere(from.response.URL) && !IntraIsFile(from);
  decide(shows ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}
@end
