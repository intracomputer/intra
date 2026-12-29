// The small apps an MCP server brings (MCP Apps, `ui://`; ui/kit/app.blood). An app is code from a stranger, so:
// - it stands in a frame of its own (`sandbox`: scripts and forms alone) inside a page of ours that has no script the
//   app could reach. Its origin is nobody's, and what it keeps is in memory, its own, and gone with it;
// - both come from memory, once each. Nothing else is loaded into its frame, and the page of ours goes nowhere;
// - it reaches the addresses its server declared and no others, held twice: by its policy, and by a rule list that also
//   stops what a policy says nothing about (a connection or a name looked up ahead). A policy without the list shows nothing;
// - WebKit's own switches are off for what an app has no business with (kOff). One of them gone, and no app is shown;
// - it has the keys only by a press on it, and none of the Mac's own panels, menus, drags or drops;
// - it speaks to the listener below, which sits in a world of its own and hears that one frame. What it says is text to
//   us (ui/screens/code/bridge reads it), and what we say never counts as a press of the person's.
#import "host.h"
#import "pages.h"
#import <CommonCrypto/CommonDigest.h>

static NSString* const kScheme = @"intra-app";

// The features of WebKit (its own names) that are off. Without the ones in kMust an app would reach the person's things.
static NSSet<NSString*>* Must(void) {
  return [NSSet setWithArray:@[ @"AsyncClipboardAPIEnabled", @"DOMPasteAccessRequestsEnabled", @"GeolocationAPIEnabled", @"MediaDevicesEnabled",
                                @"NotificationsEnabled", @"PeerConnectionEnabled", @"ScreenCaptureEnabled", @"SpeechRecognitionEnabled", @"SpeechSynthesisAPIEnabled" ]];
}
static NSSet<NSString*>* Off(void) {
  return [Must() setByAddingObjectsFromArray:@[ @"CookieStoreAPIEnabled", @"DownloadAttributeEnabled", @"FullScreenEnabled", @"GamepadsEnabled", @"InputTypeColorEnabled", @"LinkPreconnect", @"LinkPreconnectEarlyHintsEnabled",
                                                @"MediaSessionEnabled", @"ModelElementEnabled", @"PictureInPictureAPIEnabled", @"PrivateClickMeasurementEnabled", @"ScreenWakeLockAPIEnabled", @"ServiceWorkersEnabled", @"SharedWorkerEnabled",
                                                @"StorageAccessAPIEnabled", @"WebAuthenticationEnabled", @"WebShareEnabled", @"WebShareFileAPIEnabled", @"WebTransportEnabled" ]];
}

// Whether every switch that must be off is.
static BOOL TurnOff(WKPreferences* of) {
  SEL all = NSSelectorFromString(@"_features"), set = NSSelectorFromString(@"_setEnabled:forFeature:");
  if (![WKPreferences respondsToSelector:all] || ![of respondsToSelector:set]) return NO;
  NSMutableSet* left = [Must() mutableCopy];
  for (id feature in ((NSArray * (*)(id, SEL))[WKPreferences methodForSelector:all])(WKPreferences.class, all)) {
    NSString* name = [feature valueForKey:@"key"];
    if (![Off() containsObject:name]) continue;
    ((void (*)(id, SEL, BOOL, id))[of methodForSelector:set])(of, set, NO, feature);
    [left removeObject:name];
  }
  return !left.count;
}

// WebKit lets any script copy while one of ours runs, unless it is told that ours is no press.
static SEL Quietly(void) { return NSSelectorFromString(@"_evaluateJavaScript:withSourceURL:inFrame:inContentWorld:withUserGesture:completionHandler:"); }

static WKContentWorld* Ours(void) { return [WKContentWorld worldWithName:@"intra-app"]; }

// Hears the app's frame and nothing else that can post to the page. 256 KB is the most a message of the standard takes here.
static NSString* const kHears =
    @"addEventListener('message',function(e){if(!frames.length||e.source!==frames[0])return;var said;try{said=JSON.stringify(e.data)}catch(_){return}"
     "if(typeof said!=='string')return;if(new Blob([said]).size>262144){if(e.data&&e.data.id!==undefined)frames[0].postMessage({jsonrpc:'2.0',id:e.data.id,error:{code:-32600,message:'Message too large.'}},'*');return}"
     "webkit.messageHandlers.intraApp.postMessage(said)});";
// In the app's own frame: dark or light as the window is, before the app is told and whatever it sets.
static NSString* const kLook =
    @"if(parent===top&&self!==top){var look=function(is){if(is==='dark'||is==='light')document.documentElement.style.colorScheme=is};look('%@');"
     "addEventListener('message',function(e){var m=e.data;if(e.source!==parent||!m||m.jsonrpc!=='2.0')return;"
     "look(m.method==='ui/notifications/host-context-changed'?m.params&&m.params.theme:m.result&&m.result.hostContext&&m.result.hostContext.theme)})}"
     "addEventListener('dragstart',function(e){e.preventDefault();e.stopImmediatePropagation()},true);";
// WebKit copies for any page right after a press, also words nobody picked. An app's words are copied by the person alone.
static NSString* const kNoCopy = @"Object.defineProperty(Document.prototype,'execCommand',{value:function execCommand(){return false}});";

@interface IntraApp : WKWebView
@property(nonatomic) BOOL pressed;  // the person pressed in it, and nothing was done with that yet
@end
@implementation IntraApp {
  double _at;
  BOOL _keys;
}

- (void)setPressed:(BOOL)is { _at = is ? NSProcessInfo.processInfo.systemUptime : 0; }
- (BOOL)pressed { return _at && NSProcessInfo.processInfo.systemUptime - _at < 5; }

// The keys come by a press in it: a page that asks for them, now or as it loads, never gets them.
- (BOOL)mayHaveKeys {
  if (_keys) return YES;
  NSEvent* now = NSApp.currentEvent;
  BOOL press = now.type == NSEventTypeLeftMouseDown || now.type == NSEventTypeRightMouseDown;
  return press && now.window == self.window && NSPointInRect([self convertPoint:now.locationInWindow fromView:nil], self.bounds);
}
- (BOOL)acceptsFirstResponder { return self.mayHaveKeys && [super acceptsFirstResponder]; }
// WebKit gives itself the keys with no question whether it accepts them, and the window has it down as theirs by now.
- (BOOL)becomeFirstResponder { return _keys = self.mayHaveKeys && [super becomeFirstResponder]; }
- (BOOL)resignFirstResponder {
  BOOL goes = [super resignFirstResponder];
  if (goes) _keys = NO;
  return goes;
}
- (void)mouseUp:(NSEvent*)e {
  if (NSPointInRect([self convertPoint:e.locationInWindow fromView:nil], self.bounds)) self.pressed = YES;
  [super mouseUp:e];
}
- (void)keyDown:(NSEvent*)e {
  if (!e.isARepeat && ([e.characters isEqualToString:@"\r"] || [e.characters isEqualToString:@" "])) self.pressed = YES;
  [super keyDown:e];
}

// Nothing is carried out of it or dropped into it.
- (NSDraggingSession*)beginDraggingSessionWithItems:(NSArray<NSDraggingItem*>*)items event:(NSEvent*)e source:(id<NSDraggingSource>)from { return nil; }
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)d { return NSDragOperationNone; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)d { return NSDragOperationNone; }
- (BOOL)prepareForDragOperation:(id<NSDraggingInfo>)d { return NO; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)d { return NO; }
- (void)print:(id)from {}
- (void)willOpenMenu:(NSMenu*)menu withEvent:(NSEvent*)e {
  for (NSMenuItem* item in menu.itemArray.copy)
    if (![@[ @"WKMenuItemIdentifierCopy", @"WKMenuItemIdentifierPaste" ] containsObject:item.identifier ?: @""]) [menu removeItem:item];
}
@end

// What an app does not scroll itself scrolls the chat, as from a frame in a page. It answers nothing else an app could want of
// its window, but for the camera and the microphone, which WebKit would put to the person itself.
@interface IntraAppWheel : NSObject <WKUIDelegate>
@property(nonatomic, weak) NSView* under;
@end
@implementation IntraAppWheel
- (void)_webView:(WKWebView*)web didNotHandleWheelEvent:(NSEvent*)e { [self.under scrollWheel:e]; }
- (void)webView:(WKWebView*)web
    requestMediaCapturePermissionForOrigin:(WKSecurityOrigin*)origin
                          initiatedByFrame:(WKFrameInfo*)frame
                                      type:(WKMediaCaptureType)type
                           decisionHandler:(void (^)(WKPermissionDecision))decide {
  decide(WKPermissionDecisionDeny);
}
@end

@interface IntraAppAt : IntraPageAt
@property(nonatomic) NSString* name;                 // the host of its addresses, made for this load
@property(nonatomic) NSMutableDictionary<NSString*, NSArray*>* pages;  // what is still to be handed out, by path: data and policy
@property(nonatomic) NSArray<NSString*>* frames;     // what a frame inside the app may show
@property(nonatomic) unsigned silent;                // how many looks in a row it has not answered
@property(nonatomic) unsigned said;                  // how many messages since `since`
@property(nonatomic) double since;
@end
@implementation IntraAppAt
@end

@interface IntraApps () <WKScriptMessageHandler, WKURLSchemeHandler>
@property(nonatomic, readonly) IntraAppWheel* wheel;
@end

@implementation IntraApps {
  BOOL _watching;
  BOOL _soon;  // a step is on its way
}

- (instancetype)initFor:(IntraView*)owner {
  if ((self = [super initFor:owner])) _wheel = [[IntraAppWheel alloc] init];
  return self;
}

- (NSUInteger)keeps { return 4; }  // for the scroll back

- (IntraPageAt*)make {
  IntraAppAt* w = [[IntraAppAt alloc] init];
  w.web = [self view:IntraApp.class with:nil];
  return w;
}

- (void)say:(uint32_t)what of:(uint32_t)slot {
  // Never inside a step of ours.
  dispatch_async(dispatch_get_main_queue(), ^{
    if (self.owner && !self.owner.shell) return;
    shell_app_is(self.owner.shell, slot, what);
    [self.owner step];
  });
}

// `scheme://host[:port]`, where the host may begin with `*.`: the program that keeps the app made it so
// (plugins/agents/blood/contracts/mcp_app.blood). Anything else is no address, and there is no app.
static NSString* Reach(NSString* address) {
  NSRegularExpression* is = [NSRegularExpression regularExpressionWithPattern:@"\\A(https?|wss?)://(\\*\\.)?([a-z0-9-]+(?:\\.[a-z0-9-]+)*)(:[0-9]{1,5})?\\z" options:0 error:nil];
  NSTextCheckingResult* found = [is firstMatchInString:address options:0 range:NSMakeRange(0, address.length)];
  if (!found) return nil;
  NSString* (^part)(NSUInteger) = ^NSString*(NSUInteger i) { NSRange r = [found rangeAtIndex:i]; return r.location == NSNotFound ? @"" : [address substringWithRange:r]; };
  // `http` covers `https` too, as it does in a policy.
  NSString* scheme = [part(1) isEqualToString:@"http"] || [part(1) isEqualToString:@"ws"] ? [part(1) stringByAppendingString:@"s?"] : part(1);
  return [NSString stringWithFormat:@"^%@://%@%@%@/", scheme, part(2).length ? @"[^/:@?#]+\\." : @"", [NSRegularExpression escapedPatternForString:part(3)], part(4)];
}

static NSString* Rules(NSArray<NSString*>* addresses) {
  NSMutableArray* all = [NSMutableArray arrayWithObject:@{@"trigger" : @{@"url-filter" : @".*"}, @"action" : @{@"type" : @"block"}}];
  NSMutableArray* open = [@[ [NSString stringWithFormat:@"^%@:", kScheme], @"^data:", @"^blob:", @"^about:" ] mutableCopy];
  for (NSString* address in addresses) {
    NSString* pattern = Reach(address);
    if (!pattern) return nil;
    [open addObject:pattern];
  }
  for (NSString* pattern in open)
    [all addObject:@{@"trigger" : @{@"url-filter" : pattern, @"url-filter-is-case-sensitive" : @YES}, @"action" : @{@"type" : @"ignore-previous-rules"}}];
  return [[NSString alloc] initWithData:[NSJSONSerialization dataWithJSONObject:all options:0 error:nil] encoding:NSUTF8StringEncoding];
}

// The rules of these addresses, made once; none when they can't be.
static void WithRules(NSArray<NSString*>* addresses, void (^then)(WKContentRuleList*)) {
  static WKContentRuleListStore* store;
  if (!store) {
    NSURL* at = [[NSURL fileURLWithPath:NSTemporaryDirectory() isDirectory:YES] URLByAppendingPathComponent:@"intra-app-rules" isDirectory:YES];
    [NSFileManager.defaultManager createDirectoryAtURL:at withIntermediateDirectories:YES attributes:@{NSFilePosixPermissions : @0700} error:nil];
    store = [WKContentRuleListStore storeWithURL:at];
  }
  NSString* rules = Rules(addresses);
  if (!rules || !store) return then(nil);
  NSData* text = [rules dataUsingEncoding:NSUTF8StringEncoding];
  unsigned char sum[CC_SHA256_DIGEST_LENGTH];
  CC_SHA256(text.bytes, (CC_LONG)text.length, sum);
  NSMutableString* name = [NSMutableString string];
  for (size_t i = 0; i < sizeof sum; i++) [name appendFormat:@"%02x", sum[i]];
  [store compileContentRuleListForIdentifier:name encodedContentRuleList:rules completionHandler:^(WKContentRuleList* made, NSError* why) {
    if (!made) NSLog(@"An app's rules can't be made: %@", why);
    then(made);
  }];
}

// `#rrggbbaa`, as the theme writes it.
static NSString* Color(NSString* said) {
  BOOL is = [said isKindOfClass:NSString.class] && [said rangeOfString:@"\\A#[0-9a-f]{8}\\z" options:NSRegularExpressionSearch].length;
  return is ? said : @"Canvas";
}

- (void)load:(IntraPageAt*)at from:(uint64_t)shell {
  IntraAppAt* w = (IntraAppAt*)at;
  size_t n = shell_app_page(shell, w.slot, NULL, 0);
  NSMutableData* said = [NSMutableData dataWithLength:n];
  if (n) shell_app_page(shell, w.slot, said.mutableBytes, n);
  NSDictionary* page = n ? [NSJSONSerialization JSONObjectWithData:said options:0 error:nil] : nil;
  NSString *html = page[@"html"], *policy = page[@"policy"], *look = page[@"dark"] ? @"dark" : @"light";
  NSArray* reaches = page[@"reaches"];
  uint32_t slot = w.slot;
  NSString* name = w.name = NSUUID.UUID.UUIDString.lowercaseString;
  w.pages = nil;
  w.silent = w.said = 0;
  if (!html || !policy || !reaches || [policy rangeOfCharacterFromSet:NSCharacterSet.newlineCharacterSet].length) return [self say:SHELL_APP_FAILED of:slot];
  __weak IntraApps* weak = self;
  WithRules(reaches, ^(WKContentRuleList* rules) {
    // The room may have gone to another load by now.
    if (![w.name isEqualToString:name] || ![weak.all containsObject:w]) return;
    __block BOOL shut = NO;
    WKWebView* web = [weak view:IntraApp.class with:^(WKWebViewConfiguration* how) {
      shut = TurnOff(how.preferences);
      how.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeAll;
      how.allowsAirPlayForMediaPlayback = NO;
      how.preferences.javaScriptCanOpenWindowsAutomatically = NO;
      how.preferences.elementFullscreenEnabled = NO;
      [how setURLSchemeHandler:weak forURLScheme:kScheme];
      WKUserContentController* in = how.userContentController;
      if (rules) [in addContentRuleList:rules];
      [in addScriptMessageHandler:weak contentWorld:Ours() name:@"intraApp"];
      void (^script)(NSString*, BOOL, WKContentWorld*) = ^(NSString* source, BOOL main, WKContentWorld* world) {
        [in addUserScript:[[WKUserScript alloc] initWithSource:source injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:main inContentWorld:world]];
      };
      script(kHears, YES, Ours());
      script([NSString stringWithFormat:kLook, look], NO, Ours());
      script(kNoCopy, NO, WKContentWorld.pageWorld);
    }];
    if (!rules || !shut || ![web respondsToSelector:Quietly()]) return [weak say:SHELL_APP_FAILED of:slot];
    IntraAppWheel* wheel = weak.wheel;
    wheel.under = weak.owner.ours;
    web.UIDelegate = wheel;
    web.allowsLinkPreview = NO;
    web.allowsBackForwardNavigationGestures = NO;
    [web unregisterDraggedTypes];
    NSString* ours = [NSString stringWithFormat:
        @"<!doctype html><style>html{background:%@;color-scheme:%@}html,body{margin:0;height:100%%;overflow:hidden}iframe{border:0;display:block;width:100%%;height:100%%}</style>"
         "<iframe sandbox=\"allow-scripts allow-forms\" referrerpolicy=\"no-referrer\" src=\"%@://%@/app\"></iframe>", Color(page[@"page"]), look, kScheme, name];
    w.pages = [@{
      @"/" : @[ ours, [NSString stringWithFormat:@"default-src 'none'; style-src 'unsafe-inline'; frame-src %@:", kScheme] ],
      @"/app" : @[ html, [@"sandbox allow-scripts allow-forms; " stringByAppendingString:policy] ],
    } mutableCopy];
    w.frames = page[@"frames"];
    [weak put:web in:w];
    [web loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:[NSString stringWithFormat:@"%@://%@/", kScheme, name]]]];
    [weak watch];
  });
}

- (void)webView:(WKWebView*)web startURLSchemeTask:(id<WKURLSchemeTask>)task {
  IntraAppAt* w = [self of:web];
  NSURL* url = task.request.URL;
  NSArray* page = [url.host isEqualToString:w.name] ? w.pages[url.path.length ? url.path : @"/"] : nil;
  if (!page) return [task didFailWithError:[NSError errorWithDomain:NSURLErrorDomain code:NSURLErrorResourceUnavailable userInfo:nil]];
  [w.pages removeObjectForKey:url.path.length ? url.path : @"/"];
  [task didReceiveResponse:[[NSHTTPURLResponse alloc] initWithURL:url statusCode:200 HTTPVersion:@"HTTP/1.1" headerFields:@{
    @"Content-Type" : @"text/html; charset=utf-8", @"Content-Security-Policy" : page[1], @"Referrer-Policy" : @"no-referrer", @"X-Content-Type-Options" : @"nosniff"
  }]];
  [task didReceiveData:[page[0] dataUsingEncoding:NSUTF8StringEncoding]];
  [task didFinish];
}
- (void)webView:(WKWebView*)web stopURLSchemeTask:(id<WKURLSchemeTask>)task {}

// Its two pages, once each; and in a frame of the app's own, a page it wrote or one of an address declared for that.
- (void)webView:(WKWebView*)web
    decidePolicyForNavigationAction:(WKNavigationAction*)to
                    decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
  IntraAppAt* w = [self of:web];
  NSURL* url = to.request.URL;
  NSString* scheme = url.scheme.lowercaseString;
  BOOL goes = NO;
  if (w && to.targetFrame && !to.shouldPerformDownload) {
    if ([scheme isEqualToString:kScheme]) goes = [url.host isEqualToString:w.name] && w.pages[url.path.length ? url.path : @"/"] && to.targetFrame.isMainFrame == (url.path.length <= 1);
    else if (!to.targetFrame.isMainFrame && ([scheme isEqualToString:@"blob"] || [scheme isEqualToString:@"about"])) goes = YES;
    else if (!to.targetFrame.isMainFrame)
      for (NSString* address in w.frames) {
        NSString* pattern = Reach(address);
        if (pattern && [url.absoluteString rangeOfString:pattern options:NSRegularExpressionSearch].length) goes = YES;
      }
  }
  decide(goes ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView*)web
    decidePolicyForNavigationResponse:(WKNavigationResponse*)from
                      decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
  decide(IntraIsFile(from) ? WKNavigationResponsePolicyCancel : WKNavigationResponsePolicyAllow);
}
- (void)webView:(WKWebView*)web didFinishNavigation:(WKNavigation*)to { [self say:SHELL_APP_CAME of:((IntraPageAt*)[self of:web]).slot]; }

// Its process ended: nothing loads it again but the person.
- (void)webViewWebContentProcessDidTerminate:(WKWebView*)web { [self stopped:[self of:web]]; }

- (void)stopped:(IntraAppAt*)w {
  if (!w) return;
  // Not left to end by itself: it would go on for as long as it likes.
  SEL kill = NSSelectorFromString(@"_killWebContentProcess");
  if (w.name && [w.web respondsToSelector:kill]) {
    w.web.navigationDelegate = nil;
    ((void (*)(id, SEL))[w.web methodForSelector:kill])(w.web, kill);
  }
  w.silent = 0;
  w.pages = nil;
  w.name = nil;
  [self put:[self view:IntraApp.class with:nil] in:w];
  [self say:SHELL_APP_STOPPED of:w.slot];
}

// ---- What is said

static const unsigned kMostSaid = 400;  // a second: a page that tells its height at every frame stays far below

- (void)userContentController:(WKUserContentController*)in didReceiveScriptMessage:(WKScriptMessage*)said {
  IntraAppAt* w = [self of:said.webView];
  if (!w || !said.frameInfo.isMainFrame || ![said.body isKindOfClass:NSString.class] || (self.owner && !self.owner.shell)) return;
  // One that talks without end would have the window do nothing but listen.
  double now = NSProcessInfo.processInfo.systemUptime;
  if (now - w.since > 1) {
    w.since = now;
    w.said = 0;
  }
  if (++w.said > kMostSaid) return [self stopped:w];
  const char* text = [said.body UTF8String];
  IntraApp* web = (IntraApp*)w.web;
  // One press is good for one thing.
  if (shell_app_says(self.owner.shell, w.slot, (const uint8_t*)text, strlen(text), web.pressed)) web.pressed = NO;
  // Many come at once: one step is for all of them.
  if (_soon) return;
  _soon = YES;
  dispatch_async(dispatch_get_main_queue(), ^{
    self->_soon = NO;
    [self.owner step];
  });
}

- (void)run:(NSString*)script in:(WKWebView*)web then:(void (^)(id, NSError*))then {
  ((void (*)(id, SEL, id, id, id, id, BOOL, id))[web methodForSelector:Quietly()])(web, Quietly(), script, nil, nil, Ours(), NO, then);
}

- (void)tellFrom:(uint64_t)shell {
  uint32_t slot = 0;
  for (size_t n; (n = shell_app_word(shell, &slot, NULL, 0));) {
    NSMutableData* word = [NSMutableData dataWithLength:n];
    shell_app_word(shell, &slot, word.mutableBytes, n);
    NSDictionary* said = [NSJSONSerialization JSONObjectWithData:word options:0 error:nil];
    IntraAppAt* w = nil;
    for (IntraAppAt* each in self.all) if (each.slot == slot && each.name) w = each;
    if (!w || !said) continue;
    if (said[@"say"]) {
      NSData* json = [NSJSONSerialization dataWithJSONObject:said[@"say"] options:0 error:nil];
      [self run:[NSString stringWithFormat:@"frames[0]&&frames[0].postMessage(%@,'*')", [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding]] in:w.web then:nil];
    }
    if (said[@"page"])
      [self run:[NSString stringWithFormat:@"document.documentElement.style.background='%@';document.documentElement.style.colorScheme='%@'", Color(said[@"page"]), said[@"dark"] ? @"dark" : @"light"] in:w.web then:nil];
  }
}

// ---- One that never answers is stopped: it runs in a process of its own, so the window never waits for it.

static const double kEvery = 3;
static const unsigned kSilent = 3;

- (void)watch {
  if (_watching) return;
  _watching = YES;
  __weak IntraApps* weak = self;
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(kEvery * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{ [weak look]; });
}

- (void)look {
  _watching = NO;
  BOOL any = NO;
  for (IntraAppAt* w in self.all.copy) {
    if (!w.name) continue;
    any = YES;
    if (w.silent >= kSilent) {
      [self stopped:w];
      continue;
    }
    if (w.silent++) continue;
    NSString* name = w.name;
    [self run:@"1" in:w.web then:^(id one, NSError* no) { if ([w.name isEqualToString:name]) w.silent = 0; }];
  }
  if (any) [self watch];
}
@end
