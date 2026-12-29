// What the Preview's page may open (ui/host/mac/sites.m), against a server of this run's own (sites.sh). Nothing is shown.
// `x.localhost` is a name the rule refuses and that reaches the server all the same: what it was asked there got out.
#include <netinet/in.h>
#include <sys/socket.h>
#include <unistd.h>
#import "../mac/host.h"
#import "../mac/pages.h"

static NSString* gUrl;
static int gFailed;
uint64_t shell_site_url(uint64_t shell, uint32_t slot, uint8_t* out, size_t n) {
  NSData* d = [gUrl dataUsingEncoding:NSUTF8StringEncoding];
  if (n) memcpy(out, d.bytes, MIN(n, d.length));
  return d.length;
}
static uint32_t gWhy;
// A port that was free a moment ago.
static int Closed(void) {
  struct sockaddr_in at = {.sin_family = AF_INET, .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
  socklen_t n = sizeof at;
  int s = socket(AF_INET, SOCK_STREAM, 0);
  bind(s, (struct sockaddr*)&at, n);
  getsockname(s, (struct sockaddr*)&at, &n);
  close(s);
  return ntohs(at.sin_port);
}
void shell_site_says(uint64_t shell, uint32_t slot, uint32_t what) { gWhy = what; }
static NSString* gWent;
void shell_site_went(uint64_t shell, uint32_t slot, const uint8_t* url, size_t n) { gWent = [[NSString alloc] initWithBytes:url length:n encoding:NSUTF8StringEncoding]; }
static void Say(BOOL ok, NSString* what) {
  printf("%s%s\n", ok ? "ok   " : "FAIL ", what.UTF8String);
  gFailed += !ok;
}
static void Wait(double s) { [NSRunLoop.mainRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:s]]; }
static NSString* Text(WKWebView* web) {
  __block NSString* words;
  __block BOOL done = NO;
  [web evaluateJavaScript:@"document.body.innerText" completionHandler:^(id said, NSError* no) { words = [said description]; done = YES; }];
  for (int i = 0; !done && i < 200; i++) Wait(0.01);
  return words ?: @"";
}

int main(int argc, char** argv) {
  @autoreleasepool {
    [NSApplication sharedApplication].activationPolicy = NSApplicationActivationPolicyProhibited;
    NSString* port = @(argv[1]);
    NSString* log = @(argv[2]);
    for (NSString* url in @[ @"http://localhost:3000/", @"https://LocalHost/a?b=1", @"http://127.0.0.1/", @"http://127.8.9.10:80/x", @"http://[::1]:8080/" ]) Say(IntraIsHere([NSURL URLWithString:url]), [@"is here: " stringByAppendingString:url]);
    for (NSString* url in @[
           @"http://example.com/", @"http://localhost.example.com/", @"http://x.localhost/", @"http://127.0.0.1.example.com/", @"http://128.0.0.1/", @"http://0.0.0.0/", @"http://192.168.0.2/", @"http://[::2]/",
           @"http://localhost@example.com/", @"http://localhost:80@example.com/", @"http://me@localhost/", @"http://me:word@localhost/", @"http://:word@localhost/", @"file:///etc/hosts", @"ftp://localhost/",
           @"about:blank", @"data:text/html,hi", @"javascript:1", @"http:///x"
         ])
      Say(!IntraIsHere([NSURL URLWithString:url]), [@"is not: " stringByAppendingString:url]);
    Say(!IntraIsHere(nil), @"nor is no address");

    IntraView* none = nil;
    IntraSites* sites = [[IntraSites alloc] initFor:none];
    IntraPageAt* at = [sites make];
    __block int slot = 0;
    [sites.all addObject:at];
    NSString* (^open)(NSString*) = ^(NSString* path) {
      gUrl = [path hasPrefix:@"/"] ? [NSString stringWithFormat:@"http://localhost:%@%@", port, path] : path;
      at.slot = ++slot;
      gWhy = 0;
      gWent = nil;
      [sites load:at from:1];
      Wait(0.5);
      for (int i = 0; at.web.loading && i < 300; i++) Wait(0.01);
      return Text(at.web);
    };
    NSString* (^asked)(void) = ^{ return [NSString stringWithContentsOfFile:log encoding:NSUTF8StringEncoding error:NULL] ?: @""; };
    Say([open(@"/ok") containsString:@"fine"], @"a page of this Mac shows");
    Say([open(@"/here") containsString:@"fine"] && [at.web.URL.host isEqualToString:@"127.0.0.1"], @"and so does the one it redirects to on this Mac");
    Say(!gWhy, @"and nothing is said of a page that came");
    Say([gWent hasSuffix:@"/ok"] && [gWent hasPrefix:@"http://127.0.0.1:"], @"whose address is told");
    Say([open(@"/ok") containsString:@"fine"] && !gWent, @"and nothing is told of a page that stayed where it was asked for");
    NSString* next = open(@"/link");
    WKWebView* stays = at.web;
    Say([next containsString:@"fine"] && [gWent hasSuffix:@"/ok"], [@"a link followed in the page is told: " stringByAppendingString:gWent ?: @"nothing"]);
    open(@"/ok");
    Say(at.web == stays, @"and loading that address again keeps the view");
    // A page never stands under an address that is not its own.
    // Port 1 is one WebKit itself never asks; the other is one nobody listens on.
    NSString* dead = [NSString stringWithFormat:@"http://localhost:%d/", Closed()];
    for (NSString* to in @[ @"/out", dead, @"http://localhost:1/", @"http://example.com/" ]) {
      BOOL was = [open(@"/ok") containsString:@"fine"];
      NSString* now = open(to);
      Wait(0.3);
      uint32_t why = [to hasPrefix:@"http://localhost"] ? SHELL_SITE_SILENT : SHELL_SITE_ELSEWHERE;
      Say(was && ![now containsString:@"fine"] && gWhy == why, [NSString stringWithFormat:@"after /ok, %@ leaves an empty page and says why: '%@', %u", to, now, gWhy]);
    }
    open(@"/ok");
    WKWebView* same = at.web;
    Say([open(@"/ok") containsString:@"fine"] && at.web == same, @"the same address again keeps its view");
    for (NSString* path in @[ @"/out", @"/frame", @"/frame-out", @"/script", @"/form", @"/pop", @"/script-file", @"/script-user" ]) {
      open(path);
      Wait(0.5);
      NSURL* url = at.web.URL;
      Say(![asked() containsString:@"secret"] && (!url || IntraIsHere(url) || [url.absoluteString isEqualToString:@"about:blank"]), [NSString stringWithFormat:@"%@ gets nowhere: at %@", path, url]);
    }
    open(@"/ok");
    Say(![open(@"/file") containsString:@"kept"], @"a download is refused");
    NSString* user = [NSString stringWithFormat:@"http://me@localhost:%@/secret", port];
    open(user);
    Say(![asked() containsString:@"secret"], @"nor is an address with a user in it asked for");
    Say(!at.web.UIDelegate && !at.web.configuration.websiteDataStore.persistent && !at.web.configuration.userContentController.userScripts.count, @"nothing is kept, and nothing of ours is in it");

    // The same place without the rule: the way out is there, so what stopped the others is the rule.
    WKWebView* bare = [[WKWebView alloc] initWithFrame:NSZeroRect];
    [bare loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:[NSString stringWithFormat:@"http://localhost:%@/out", port]]]];
    for (int i = 0; ![asked() containsString:@"secret"] && i < 300; i++) Wait(0.02);
    Say([asked() containsString:@"secret"], @"without the rule the redirect gets out");
  }
  return gFailed > 0;
}
