// The web pages that stand in our own screens: each a WKWebView of its own under the glass, in the hole its piece leaves.
// What such a page is, what it loads and what it may do is its kind's own: IntraWebs (webs.m), IntraSites (sites.m),
// IntraApps (apps.m).
#import "host.h"
#import "pages.h"

@implementation IntraPageAt
@end

BOOL IntraIsFile(WKNavigationResponse* from) {
  NSHTTPURLResponse* said = [from.response isKindOfClass:NSHTTPURLResponse.class] ? (NSHTTPURLResponse*)from.response : nil;
  return !from.canShowMIMEType || [[said valueForHTTPHeaderField:@"Content-Disposition"].lowercaseString hasPrefix:@"attachment"];
}

@implementation IntraPages {
  unsigned _round;
}

- (instancetype)initFor:(IntraView*)owner {
  if (!(self = [super init])) return nil;
  _owner = owner;
  _all = [NSMutableArray array];
  return self;
}

- (IntraPageAt*)at:(uint32_t)slot {
  for (IntraPageAt* w in _all) if (w.slot == slot) return w;
  return nil;
}

- (NSView*)webAt:(uint32_t)slot {
  IntraPageAt* w = [self at:slot];
  return w.box.superview && !w.box.hidden ? w.web : nil;
}

- (id)of:(WKWebView*)web {
  for (IntraPageAt* w in _all) if (w.web == web) return w;
  return nil;
}

- (WKWebView*)view:(Class)kind with:(void (^)(WKWebViewConfiguration*))more {
  WKWebViewConfiguration* how = [[WKWebViewConfiguration alloc] init];
  how.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
  if (more) more(how);
  WKWebView* web = [[kind alloc] initWithFrame:NSZeroRect configuration:how];
  web.navigationDelegate = self;
  return web;
}

// The controller holds its handlers: a view that ends lets them go.
- (void)end:(WKWebView*)web {
  [web.configuration.userContentController removeAllScriptMessageHandlers];
  web.navigationDelegate = nil;
  [web stopLoading];
}

- (void)put:(WKWebView*)web in:(IntraPageAt*)at {
  WKWebView* old = at.web;
  web.frame = old.frame;
  [self end:old];
  if (old.superview) [old.superview replaceSubview:old with:web];
  at.web = web;
}

// It went away under us (its process ended): the next step loads it again.
- (void)webViewWebContentProcessDidTerminate:(WKWebView*)web { ((IntraPageAt*)[self of:web]).rev = -1; }

- (IntraPageAt*)make { return nil; }
- (NSUInteger)keeps { return 0; }
- (void)load:(IntraPageAt*)at from:(uint64_t)shell {}
- (void)stand:(IntraPageAt*)at page:(double)page by:(double)by x:(double)x y:(double)y {}

- (IntraPageAt*)add:(uint32_t)slot {
  IntraPageAt* w = [self make];
  w.slot = slot;
  // At its full size in a box as large as what shows of it, so that it never lays out again while it scrolls.
  w.box = [[NSView alloc] initWithFrame:NSZeroRect];
  w.box.wantsLayer = YES;
  w.box.clipsToBounds = YES;
  w.box.hidden = YES;
  [w.box addSubview:w.web];
  [_all addObject:w];
  return w;
}

- (void)drop:(IntraPageAt*)w {
  [self end:w.web];
  [w.box removeFromSuperview];
  [_all removeObject:w];
}

// `rows` of each page wanted: slot, rev, the whole x y w h, what shows x y w h, the bottom corners' radius, and how it stands.
- (BOOL)place:(const double*)rows count:(size_t)count from:(uint64_t)shell {
  if (!count && !_all.count) return NO;
  BOOL moved = NO;
  _round++;
  NSView* frame = _owner.superview;
  for (size_t i = 0; i < count; i++) {
    const double* r = rows + i * SHELL_WEB_ROW;
    uint32_t slot = (uint32_t)r[0];
    IntraPageAt* w = [self at:slot];
    BOOL fresh = !w || w.rev != r[1];
    if (!w) w = [self add:slot];
    w.seen = _round;
    NSRect full = NSMakeRect(r[2], r[3], r[4], r[5]);
    NSRect shows = NSIntersectionRect(NSMakeRect(r[6], r[7], r[8], r[9]), _owner.bounds);
    if (NSIsEmptyRect(shows)) shows = NSZeroRect;
    if (!NSEqualRects(full, w.full) || !NSEqualRects(shows, w.shows) || w.round != r[10] || !w.box.superview) {
      moved = YES;
      w.full = full;
      w.shows = shows;
      w.round = r[10];
      [self lay:w in:frame];
    }
    if (fresh) {
      w.rev = r[1];
      [self load:w from:shell];
    }
    [self stand:w page:r[11] by:r[12] x:r[13] y:r[14]];
  }
  NSUInteger away = 0;
  for (IntraPageAt* w in _all.reverseObjectEnumerator.allObjects) {
    if (w.seen == _round) continue;
    if (!NSIsEmptyRect(w.shows)) {
      moved = YES;
      w.shows = NSZeroRect;
      w.box.hidden = YES;
    }
    if (++away > self.keeps) [self drop:w];
  }
  return moved;
}

- (void)lay:(IntraPageAt*)w in:(NSView*)frame {
  if (w.box.superview != frame) [frame addSubview:w.box positioned:NSWindowBelow relativeTo:_owner.glass];
  w.box.hidden = NSIsEmptyRect(w.shows);
  if (w.box.hidden) return;
  [CATransaction begin];
  [CATransaction setDisableActions:YES];
  w.box.frame = [_owner convertRect:w.shows toView:frame];
  w.web.frame = [_owner convertRect:w.full toView:w.box];
  [CATransaction commit];
}

- (void)cut:(CGMutablePathRef)path height:(CGFloat)tall {
  for (IntraPageAt* w in _all) {
    if (NSIsEmptyRect(w.shows)) continue;
    NSRect r = w.shows;
    // Only the page's own end is round, and only while it shows.
    CGFloat round = NSMaxY(r) >= NSMaxY(w.full) - 0.5 ? MIN(w.round, MIN(r.size.width, r.size.height) / 2) : 0;
    CGFloat left = NSMinX(r), right = NSMaxX(r), top = tall - NSMinY(r), foot = tall - NSMaxY(r);
    CGPathMoveToPoint(path, NULL, left, top);
    CGPathAddLineToPoint(path, NULL, right, top);
    CGPathAddArcToPoint(path, NULL, right, foot, left, foot, round);
    CGPathAddArcToPoint(path, NULL, left, foot, left, top, round);
    CGPathCloseSubpath(path);
  }
}

- (void)close {
  for (IntraPageAt* w in _all.copy) [self drop:w];
}
@end
