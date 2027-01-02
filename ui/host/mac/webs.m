// The pages in the chat that are not ours: HTML an agent wrote, and diagrams (ui/kit/web.blood). Each is a
// WKWebView of its own under the glass, in the hole its piece leaves. Its source is not trusted:
// - nothing is kept or shared: a data store in memory, no base address, so no site's cookies or storage;
// - no network: the policy below comes before the source, which cannot relax it;
// - no way out: only our own load goes through; links, forms and scripts that go elsewhere, new windows and
//   downloads are refused;
// - no bridge: its height, a number, and what it says the person would send, which it writes on its own body, are read and
//   sent from a world the page neither sees nor posts to. The app shows those words and sends them only on its own button.
#import "host.h"
#import "pages.h"

static NSString* const kPolicy =
    @"<!doctype html><meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; "
     "script-src 'unsafe-inline'; img-src data:; font-src data:\">";
static NSString* const kDiagrams = @"<script id=\"diagrams\"></script>";  // web.blood DIAGRAMS
static NSString* const kFills = @"<script id=\"fills\"></script>";        // web.blood FILLS
static NSString* const kTheme = @"<style id=\"theme\">";                 // web.blood Theme.css

// Our own faces, which a page with no way out can't fetch.
static NSString* Faces(void) {
  static NSString* all;
  static dispatch_once_t once;
  dispatch_once(&once, ^{
    NSMutableString* out = [NSMutableString stringWithString:@"<style>"];
    NSString* at = [NSBundle.mainBundle.resourcePath stringByAppendingPathComponent:@"fonts"];
    NSArray<NSArray<NSString*>*>* faces = @[ @[ @"Host Grotesk", @"100 900", @"HostGrotesk.ttf" ], @[ @"CommitMono", @"400", @"CommitMono-400.ttf" ], @[ @"CommitMono", @"500", @"CommitMono-500.ttf" ] ];
    for (NSArray<NSString*>* f in faces) {
      NSData* d = [NSData dataWithContentsOfFile:[at stringByAppendingPathComponent:f[2]]];
      if (!d) { NSLog(@"A face of ours is missing: %@", f[2]); continue; }
      [out appendFormat:@"@font-face{font-family:'%@';font-weight:%@;src:url(data:font/ttf;base64,%@)}", f[0], f[1], [d base64EncodedStringWithOptions:0]];
    }
    [out appendString:@"</style>"];
    all = out;
  });
  return all;
}

// What stands open in a page, by what its summaries say, and the same put back into the page written after it.
static NSString* const kFolds = @"JSON.stringify([...document.querySelectorAll('details')].map(function(d){var s=d.querySelector('summary');return[s?s.textContent:'',d.open]}))";
static NSString* const kRefold = @"(function(was){var m=new Map(was);document.querySelectorAll('details').forEach(function(d){var s=d.querySelector('summary'),k=s?s.textContent:'';if(m.has(k))d.open=m.get(k)})})(%@)";

// The page's height, once it is laid and whenever it changes; 0 once when it only follows its room (a viewport
// height unit), which would grow without end. Growth right after the room grew, twice running, is only a
// suspicion: the script then asks for the room before, once. A page that follows comes back with it.
static NSString* const kHeight =
    @"(function(){var h=window.webkit&&window.webkit.messageHandlers&&window.webkit.messageHandlers.intraHeight;if(!h)return;"
     "var last,at,chased=0,posts=0,since=0,probe,cleared=false,stopped=false;"
     "function post(v){var t=Date.now();if(t-since>5000){since=t;posts=0;}stopped=v===0||++posts>300;h.postMessage(stopped?0:v);}"
     "function measure(e){if(stopped||!window.innerWidth)return;var r=document.documentElement,view=window.innerHeight;"
     "var height=Math.ceil(r.scrollHeight>r.clientHeight?r.scrollHeight:r.getBoundingClientRect().height);"
     "if(probe){if(!e||e.type!=='resize'||view===probe.view)return;var dv=view-probe.view,dh=height-probe.height;"
     "probe=null;last=height;at=view;chased=0;cleared=true;post(dh*dv>0&&Math.abs(dh)>=Math.abs(dv)-1?0:height);return;}"
     "if(height===last){if(view!==at){at=view;chased=0;}return;}"
     "chased=last!==undefined&&(height-last)*(view-at)>0?chased+1:0;var back=at;last=height;at=view;"
     "if(chased>=2&&!cleared){probe={view:view,height:height};post(back);return;}"
     "post(height);}"
     "var o=window.ResizeObserver&&new ResizeObserver(measure);"
     "if(o){o.observe(document.documentElement);if(document.body)o.observe(document.body);}"
     "window.addEventListener('load',measure);window.addEventListener('resize',measure);measure();})();";

// What the page says the person would send (`data-answer` on its body), each time it changes. A page that changes it
// without end is no longer heard.
static NSString* const kAnswer =
    @"(function(){var h=window.webkit&&window.webkit.messageHandlers&&window.webkit.messageHandlers.intraHeight;if(!h)return;"
     "var said='',posts=0,since=0;"
     "function read(){var b=document.body,w=String(b&&b.getAttribute('data-answer')||'').slice(0,400);if(w===said)return;"
     "var t=Date.now();if(t-since>5000){since=t;posts=0;}if(++posts>300)return;said=w;h.postMessage(w);}"
     "new MutationObserver(read).observe(document.documentElement,{subtree:true,childList:true,attributes:true,attributeFilter:['data-answer']});"
     "window.addEventListener('load',read);read();})();";

// The wheel scrolls the chat, unless the page is taller than its room or has all of it (it may scroll parts of its own). With Command or Control, and two fingers that pinch, it is
// for what holds the page, which says how large it is.
@interface IntraWeb : WKWebView
@property(nonatomic, weak) NSView* under;
@property(nonatomic) CGFloat tall;
@property(nonatomic) BOOL fills;
@end
@implementation IntraWeb
- (void)scrollWheel:(NSEvent*)e {
  BOOL sizes = (e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl)) != 0;
  if (self.under && (sizes || (!self.fills && self.tall <= self.bounds.size.height + 1))) [self.under scrollWheel:e];
  else [super scrollWheel:e];
}
- (void)magnifyWithEvent:(NSEvent*)e {
  [self.under magnifyWithEvent:e];
}
// Escape is the app's, as where nothing of a page was pressed: it closes what the page stands in.
- (void)keyDown:(NSEvent*)e {
  NSView* under = self.under;
  if (e.keyCode != 53 || !under) return [super keyDown:e];
  [self.window makeFirstResponder:under];
  [under keyDown:e];
}
@end

@interface IntraWebs () <WKScriptMessageHandler>
@end

// One of these pages: its own load is the only one that goes through.
@interface IntraWebAt : IntraPageAt
@property(nonatomic) BOOL loaded;
@property(nonatomic, copy) NSString* rest;  // what it was loaded with, apart from the theme
@property(nonatomic, copy) NSString* folds;
@property(nonatomic) unsigned turn;    // the load asked for last
@property(nonatomic) CATransform3D drawn;  // how large its diagram is drawn (m11), and where (m41, m42)
@property(nonatomic) CATransform3D wants;
@property(nonatomic) BOOL drawing;
@end
@implementation IntraWebAt
@end

@implementation IntraWebs

- (NSUInteger)keeps { return 8; }  // for the scroll back

- (IntraPageAt*)make {
  WKContentWorld* apart = [WKContentWorld worldWithName:@"intra-height"];
  IntraWebAt* w = [[IntraWebAt alloc] init];
  w.web = [self view:IntraWeb.class with:^(WKWebViewConfiguration* how) {
    [how.userContentController addScriptMessageHandler:self contentWorld:apart name:@"intraHeight"];
    [how.userContentController addUserScript:[[WKUserScript alloc] initWithSource:kHeight
                                                                   injectionTime:WKUserScriptInjectionTimeAtDocumentEnd
                                                                forMainFrameOnly:YES
                                                                  inContentWorld:apart]];
    [how.userContentController addUserScript:[[WKUserScript alloc] initWithSource:kAnswer
                                                                   injectionTime:WKUserScriptInjectionTimeAtDocumentEnd
                                                                forMainFrameOnly:YES
                                                                  inContentWorld:apart]];
  }];
  ((IntraWeb*)w.web).under = self.owner.ours;
  // A view with no page yet is white: until its first one has loaded, what stands behind it shows.
  [w.web setValue:@NO forKey:@"drawsBackground"];
  w.drawn = w.wants = CATransform3DIdentity;
  return w;
}

- (void)stand:(IntraPageAt*)at page:(double)page by:(double)by x:(double)x y:(double)y {
  IntraWebAt* w = (IntraWebAt*)at;
  // One that is not a number is never equal to itself, and would be asked for again for ever.
  if (!isfinite(page) || !isfinite(by) || !isfinite(x) || !isfinite(y)) return;
  if (w.web.pageZoom != page) w.web.pageZoom = page;
  w.wants = CATransform3DScale(CATransform3DMakeTranslation(x, y, 0), by, by, 1);
  [self draw:w];
}

// The diagram moves in its page. One step at a time: while the page takes one, the last asked for waits.
- (void)draw:(IntraWebAt*)w {
  if (w.drawing || CATransform3DEqualToTransform(w.drawn, w.wants)) return;
  CATransform3D to = w.wants;
  WKWebView* web = w.web;
  w.drawing = YES;
  NSString* how = [NSString stringWithFormat:@"var d=document.getElementById('d');if(d){document.documentElement.style.overflow='hidden';d.style.transform='translate(%fpx,%fpx) scale(%f)'}", to.m41, to.m42, to.m11];
  __weak IntraWebs* all = self;
  [web evaluateJavaScript:how
                  inFrame:nil
           inContentWorld:[WKContentWorld worldWithName:@"intra-height"]
        completionHandler:^(id said, NSError* why) {
          w.drawing = NO;
          if (why || w.web != web) return;
          w.drawn = to;
          [all draw:w];
        }];
}

- (void)webView:(WKWebView*)web didFinishNavigation:(WKNavigation*)to {
  IntraWebAt* w = [self of:web];
  [web setValue:@YES forKey:@"drawsBackground"];
  w.drawn = CATransform3DIdentity;
  [self draw:w];
  if (w.folds) [web evaluateJavaScript:[NSString stringWithFormat:kRefold, w.folds] inFrame:nil inContentWorld:[WKContentWorld worldWithName:@"intra-height"] completionHandler:nil];
  w.folds = nil;
}

- (void)load:(IntraPageAt*)at from:(uint64_t)shell {
  IntraWebAt* w = (IntraWebAt*)at;
  size_t n = shell_web_page(shell, w.slot, NULL, 0);
  NSMutableData* page = [NSMutableData dataWithLength:n];
  if (n) shell_web_page(shell, w.slot, page.mutableBytes, n);
  NSString* said = [[NSString alloc] initWithData:page encoding:NSUTF8StringEncoding] ?: @"";
  NSRange gap = [said rangeOfString:kDiagrams];
  if (gap.location != NSNotFound) {
    NSString* path = [NSBundle.mainBundle.resourcePath stringByAppendingPathComponent:@"fonts/mermaid.js"];
    NSString* draws = [NSString stringWithContentsOfFile:path encoding:NSUTF8StringEncoding error:NULL];
    if (!draws) NSLog(@"What draws diagrams is missing: %@", path);
    said = [said stringByReplacingCharactersInRange:gap withString:[NSString stringWithFormat:@"<script>%@</script>", draws ?: @""]];
  }
  // Only a mark that stands first counts: what an agent wrote comes after the theme.
  BOOL fills = [said hasPrefix:kFills];
  // Another theme alone is put into the page as it stands: nothing of it loads again, so what is open stays open.
  NSString* theme = nil;
  NSString* rest = said;
  NSRange from = [said rangeOfString:kTheme];
  if (from.location != NSNotFound) {
    NSUInteger start = NSMaxRange(from);
    NSRange end = [said rangeOfString:@"</style>" options:0 range:NSMakeRange(start, said.length - start)];
    if (end.location != NSNotFound) {
      theme = [said substringWithRange:NSMakeRange(start, end.location - start)];
      rest = [said stringByReplacingCharactersInRange:NSMakeRange(start, end.location - start) withString:@""];
    }
  }
  unsigned turn = ++w.turn;
  WKContentWorld* apart = [WKContentWorld worldWithName:@"intra-height"];
  if (theme && gap.location == NSNotFound && [rest isEqualToString:w.rest]) {
    NSData* quoted = [NSJSONSerialization dataWithJSONObject:@[ theme ] options:0 error:NULL];
    NSString* put = [NSString stringWithFormat:@"var t=document.getElementById('theme');if(t)t.textContent=%@[0]", [[NSString alloc] initWithData:quoted encoding:NSUTF8StringEncoding]];
    [w.web evaluateJavaScript:put inFrame:nil inContentWorld:apart completionHandler:nil];
    return;
  }
  BOOL again = w.rest != nil;
  w.rest = rest;
  NSString* whole = [NSString stringWithFormat:@"%@%@%@", kPolicy, Faces(), said];
  WKWebView* web = w.web;
  void (^go)(NSString*) = ^(NSString* folds) {
    if (w.turn != turn || w.web != web) return;
    w.folds = folds;
    w.loaded = NO;
    ((IntraWeb*)web).tall = 0;
    ((IntraWeb*)web).fills = fills;
    [web loadHTMLString:whole baseURL:nil];
  };
  if (!again) return go(nil);
  [web evaluateJavaScript:kFolds inFrame:nil inContentWorld:apart completionHandler:^(id open, NSError* why) { go([open isKindOfClass:NSString.class] ? open : nil); }];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView*)web {
  ((IntraWebAt*)[self of:web]).rest = nil;
  [super webViewWebContentProcessDidTerminate:web];
}

// Our own load is the first of the page's own frame, and the only one that goes through.
- (void)webView:(WKWebView*)web
    decidePolicyForNavigationAction:(WKNavigationAction*)to
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
  IntraWebAt* w = [self of:web];
  BOOL ours = w && !w.loaded && to.targetFrame.isMainFrame;
  if (ours) w.loaded = YES;
  decide(ours ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)userContentController:(WKUserContentController*)from didReceiveScriptMessage:(WKScriptMessage*)said {
  if ([said.body isKindOfClass:NSString.class]) {
    IntraWebAt* at = [self of:said.webView];
    NSData* words = [(NSString*)said.body dataUsingEncoding:NSUTF8StringEncoding allowLossyConversion:YES];
    if (!at || !self.owner.shell) return;
    shell_web_answers(self.owner.shell, at.slot, words.bytes, words.length);
    [self.owner step];
    return;
  }
  if (![said.body isKindOfClass:NSNumber.class]) return;
  double tall = [said.body doubleValue];
  if (!isfinite(tall) || tall < 0) return;
  IntraWebAt* w = [self of:said.webView];
  if (!w) return;
  ((IntraWeb*)w.web).tall = tall;
  if (!self.owner.shell) return;
  shell_web_says(self.owner.shell, w.slot, MIN(tall, 20000));
  [self.owner step];
}
@end
