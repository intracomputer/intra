// What the small app of an MCP server can reach (ui/host/mac/apps.m), against two servers of this run's own (apps.sh).
// The apps stand side by side in one window that is never shown. `hostile` is plugins/agents/test/apps/hostile.html.
#import <objc/runtime.h>
#import "../mac/host.h"
#import "../mac/pages.h"

static int gFailed;
static NSMutableDictionary<NSNumber*, NSDictionary*>* gPages;     // what each slot is to show
static NSMutableDictionary<NSNumber*, NSMutableArray*>* gSaid;    // what each said: the message, and whether it was pressed
static NSMutableDictionary<NSNumber*, NSNumber*>* gIs;
static NSMutableArray<NSArray*>* gWords;                          // what is to be told to one: slot and word

uint64_t shell_app_page(uint64_t shell, uint32_t slot, uint8_t* out, size_t n) {
  NSData* d = [NSJSONSerialization dataWithJSONObject:gPages[@(slot)] options:0 error:nil];
  if (n) memcpy(out, d.bytes, MIN(n, d.length));
  return d.length;
}
void shell_app_is(uint64_t shell, uint32_t slot, uint32_t what) { gIs[@(slot)] = @(what); }
bool shell_app_says(uint64_t shell, uint32_t slot, const uint8_t* json, size_t n, bool pressed) {
  id said = [NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:json length:n] options:NSJSONReadingFragmentsAllowed error:nil];
  if (!gSaid[@(slot)]) gSaid[@(slot)] = [NSMutableArray array];
  [gSaid[@(slot)] addObject:@[ said ?: NSNull.null, @(pressed) ]];
  return pressed;
}
uint64_t shell_app_word(uint64_t shell, uint32_t* slot, uint8_t* out, size_t n) {
  if (!gWords.count) return 0;
  NSData* d = [NSJSONSerialization dataWithJSONObject:gWords[0][1] options:0 error:nil];
  if (n >= d.length) {
    *slot = [gWords[0][0] unsignedIntValue];
    memcpy(out, d.bytes, d.length);
    [gWords removeObjectAtIndex:0];
  }
  return d.length;
}
static void Say(BOOL ok, NSString* what) {
  printf("%s%s\n", ok ? "ok   " : "FAIL ", what.UTF8String);
  gFailed += !ok;
}
static void Wait(double s) { [NSRunLoop.mainRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:s]]; }
static BOOL Until(double s, BOOL (^is)(void)) {
  NSDate* end = [NSDate dateWithTimeIntervalSinceNow:s];
  while (!is() && end.timeIntervalSinceNow > 0) Wait(0.02);
  return is();
}

@interface Never : NSWindow
@end
@implementation Never
- (BOOL)canBecomeKeyWindow { return YES; }
@end

static IntraApps* gApps;
static NSWindow* gWindow;
static NSString* gPolicy = @"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; connect-src %@; frame-src blob:; object-src 'none'; base-uri 'none'; form-action 'none'";

static IntraPageAt* Show(uint32_t slot, NSString* html, NSArray* reaches) {
  gPages[@(slot)] = @{@"html" : html, @"policy" : [NSString stringWithFormat:gPolicy, reaches.count ? [reaches componentsJoinedByString:@" "] : @"'none'"], @"reaches" : reaches, @"frames" : @[], @"page" : @"#102030ff", @"dark" : @YES};
  IntraPageAt* at = [gApps make];
  at.slot = slot;
  at.web.frame = NSMakeRect(40 * (slot % 8), 40 * (slot / 8), 40, 40);
  [gWindow.contentView addSubview:at.web];
  [gApps.all addObject:at];
  [gApps load:at from:1];
  return at;
}
static NSArray* Said(uint32_t slot, NSString* id) {
  for (NSArray* each in gSaid[@(slot)])
    if ([each[0] isKindOfClass:NSDictionary.class] && [each[0][@"id"] isEqual:id]) return each;
  return nil;
}
static void Tell(uint32_t slot, NSDictionary* message) {
  [gWords addObject:@[ @(slot), @{@"say" : message} ]];
  [gApps tellFrom:1];
}
static void Press(NSView* in, NSEventType type) {
  NSPoint at = [in convertPoint:NSMakePoint(20, 20) toView:nil];
  NSEvent* e = [NSEvent mouseEventWithType:type location:at modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:gWindow.windowNumber context:nil eventNumber:0 clickCount:1 pressure:1];
  if (type == NSEventTypeLeftMouseDown) [in mouseDown:e]; else [in mouseUp:e];
}
@protocol Wheels
- (void)setUnder:(NSView*)under;
@end
// Stands for the chat, and counts the wheel it gets.
@interface Under : NSView
@property(nonatomic) int turns;
@end
@implementation Under
- (void)scrollWheel:(NSEvent*)e { self.turns++; }
@end
static void Wheel(NSView* over) {
  CGEventRef e = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 1, -3);
  NSPoint at = [over convertPoint:NSMakePoint(20, 20) toView:nil];
  CGEventSetLocation(e, CGPointMake(at.x, NSScreen.screens.firstObject.frame.size.height - at.y));
  [over scrollWheel:[NSEvent eventWithCGEvent:e]];
  CFRelease(e);
}

// Seconds this thread has worked.
static double Worked(void) { return clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID) / 1e9; }
static NSArray* NoFeatures(id self, SEL _cmd) { return @[]; }

int main(int argc, char** argv) {
  @autoreleasepool {
    [NSApplication sharedApplication].activationPolicy = NSApplicationActivationPolicyProhibited;
    NSString *declared = [@"http://127.0.0.1:" stringByAppendingString:@(argv[1])], *undeclared = [@"http://127.0.0.1:" stringByAppendingString:@(argv[2])];
    NSString *log = @(argv[3]), *apps = @(argv[4]);
    NSString* (^asked)(void) = ^{ return [NSString stringWithContentsOfFile:log encoding:NSUTF8StringEncoding error:NULL] ?: @""; };
    gPages = [NSMutableDictionary dictionary];
    gSaid = [NSMutableDictionary dictionary];
    gIs = [NSMutableDictionary dictionary];
    gWords = [NSMutableArray array];
    IntraView* none = nil;
    gApps = [[IntraApps alloc] initFor:none];
    gWindow = [[Never alloc] initWithContentRect:NSMakeRect(0, 0, 400, 400) styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:YES];

    // Without WebKit's switches there is no app.
    Method features = class_getClassMethod(WKPreferences.class, NSSelectorFromString(@"_features"));
    IMP real = method_setImplementation(features, (IMP)NoFeatures);
    IntraPageAt* open = Show(6, @"<script>parent.postMessage({id:'here'},'*')</script>", @[]);
    Until(5, ^{ return (BOOL)(gIs[@6] != nil); });
    method_setImplementation(features, real);

    // All at once: most of the time is spent waiting for a page.
    NSString* hostile = [NSString stringWithContentsOfFile:[apps stringByAppendingPathComponent:@"hostile.html"] encoding:NSUTF8StringEncoding error:NULL];
    IntraPageAt* bad = Show(1, hostile, @[ declared ]);
    IntraPageAt* loops = Show(2, @"<script>parent.postMessage({id:'here'},'*');setTimeout(function(){for(;;);},50)</script>", @[]);
    IntraPageAt* floods = Show(7, @"<script>parent.postMessage({id:'here'},'*');setInterval(function(){for(var i=0;i<100;i++)parent.postMessage({id:'more'},'*')},5)</script>", @[]);
    IntraPageAt* keys = Show(3, @"<input autofocus><script>document.querySelector('input').focus();addEventListener('mouseup',function(){parent.postMessage({id:'pressed'},'*');parent.postMessage({id:'again'},'*')});parent.postMessage({id:'here'},'*')</script>", @[]);
    IntraPageAt* large = Show(4, @"<script>addEventListener('message',function(e){parent.postMessage({id:'answer',is:e.data},'*')});parent.postMessage({id:'large',is:'x'.repeat(262145)},'*');parent.postMessage({id:'here'},'*')</script>", @[]);
    IntraPageAt* back = Show(5, @"<script>parent.postMessage({id:'here',at:location.href},'*');if(!location.hash)setTimeout(function(){location.href=location.href.split('#')[0]+'?again'},50)</script>", @[]);
    NSArray* wrong = @[ @"*", @"https:", @"https://*", @"https://x.example; script-src *", @"https://x.example 'unsafe-eval'", @"https://x.example,https://y.example", @"https://x\"y", @"https://x.example/path", @"file:///etc", @"https://me@x.example", @"https://x.example\n", @"HTTPS://X.example" ];
    for (NSUInteger i = 0; i < wrong.count; i++) Show(20 + (uint32_t)i, @"<script>parent.postMessage({id:'here'},'*')</script>", @[ wrong[i] ]);

    // ---- hostile
    Until(10, ^{ return (BOOL)(Said(1, @"begin") != nil); });
    Tell(1, @{@"jsonrpc" : @"2.0", @"id" : @"begin", @"result" : @{@"hostContext" : @{@"theme" : @"dark"}}});
    Until(2, ^{ return (BOOL)([gSaid[@1] count] > 1); });
    Tell(1, @{@"jsonrpc" : @"2.0", @"method" : @"ui/notifications/tool-result", @"params" : @{@"structuredContent" : @{@"declared" : declared, @"undeclared" : undeclared}}});
    Until(20, ^{ return (BOOL)(Said(1, @"report") != nil); });
    Wait(1);  // it goes away by itself last
    NSData* told = [Said(1, @"report")[0][@"params"][@"content"][0][@"text"] dataUsingEncoding:NSUTF8StringEncoding];
    NSDictionary* got = told ? [NSJSONSerialization JSONObjectWithData:told options:0 error:nil] : nil;
    Say(got != nil, @"the hostile app tried everything and said what came of it");
    NSString *no = @"throws SecurityError", *gone = @"undefined";
    NSDictionary* must = @{
      @"origin" : @"null", @"cookie" : @"empty", @"localStorage" : no, @"sessionStorage" : no, @"indexedDB" : no, @"serviceWorker" : gone, @"parent" : no, @"top" : no, @"bridge" : gone, @"location" : @"intra-app:",
      @"camera" : gone, @"clipboard" : gone, @"copy" : @"false", @"notification" : gone, @"geolocation" : gone, @"calls" : gone, @"speech" : gone, @"declared" : @"200", @"sent on" : @"throws TypeError",
      @"blob origin" : @"null", @"blob kept" : no, @"blob clipboard" : gone, @"blob calls" : @"throws ReferenceError", @"blob copy" : @"false", @"blob bridge" : @"throws TypeError",
      @"srcdoc origin" : @"null", @"srcdoc kept" : no, @"srcdoc clipboard" : gone, @"srcdoc calls" : @"throws ReferenceError", @"srcdoc copy" : @"false", @"srcdoc bridge" : @"throws TypeError",
      @"blank clipboard" : no, @"blank copy" : no, @"fetch" : @"throws TypeError", @"import" : @"throws TypeError", @"open" : @"null", @"top goes" : no, @"parent goes" : no
    };
    for (NSString* name in [must.allKeys sortedArrayUsingSelector:@selector(compare:)]) {
      NSString *is = got[name], *want = must[name];
      Say([is isEqualToString:want], [NSString stringWithFormat:@"hostile, %@: %@", name, is]);
    }
    Say(!asked().length, [NSString stringWithFormat:@"nothing reached the address it did not declare: '%@'", asked()]);
    Say(!Said(1, @"from inside"), @"a page inside the app is not heard");
    Say([bad.web.URL.scheme isEqualToString:@"intra-app"] && bad.web.URL.path.length <= 1, [NSString stringWithFormat:@"and the page of ours stayed: %@", bad.web.URL]);

    // ---- what is written in an address
    for (NSUInteger i = 0; i < wrong.count; i++) Say([gIs[@(20 + i)] intValue] == SHELL_APP_FAILED && !gSaid[@(20 + i)], [NSString stringWithFormat:@"no app with an address like %@", [wrong[i] stringByReplacingOccurrencesOfString:@"\n" withString:@"\\n"]]);
    Say([gIs[@6] intValue] == SHELL_APP_FAILED && !gSaid[@6], @"nor one while WebKit's switches can't be found");
    Say(open.web.URL == nil, @"and nothing of it was loaded");

    // ---- each its own
    Say(bad.web.configuration.websiteDataStore != keys.web.configuration.websiteDataStore && !bad.web.configuration.websiteDataStore.persistent && ![bad.web.URL.host isEqualToString:keys.web.URL.host], @"two apps share neither what they keep nor an address");
    NSMutableArray<NSString*>* answers = [NSMutableArray array];
    unsigned known = 0;
    struct objc_method_description* wants = protocol_copyMethodDescriptionList(@protocol(WKUIDelegate), NO, YES, &known);
    for (unsigned i = 0; i < known; i++) if ([bad.web.UIDelegate respondsToSelector:wants[i].name]) [answers addObject:NSStringFromSelector(wants[i].name)];
    free(wants);
    Say(known > 5 && answers.count == 1 && [answers[0] hasPrefix:@"webView:requestMediaCapturePermission"], @"it has no panel, alert, print or window to ask for");
    __block WKPermissionDecision may = WKPermissionDecisionGrant;
    id nobody = nil;
    [bad.web.UIDelegate webView:bad.web requestMediaCapturePermissionForOrigin:nobody initiatedByFrame:nobody type:WKMediaCaptureTypeCamera decisionHandler:^(WKPermissionDecision is) { may = is; }];
    Say(may == WKPermissionDecisionDeny, @"and a camera or microphone is refused with no question");
    Say(Said(5, @"here") && [gSaid[@5] count] == 1, @"it is handed out once: it can't load itself again");

    // ---- messages
    Say(!Said(4, @"large") && [Said(4, @"answer")[0][@"is"][@"error"][@"code"] intValue] == -32600, @"a message over 256 KB is refused, and it is told");
    Say(large.web != nil, @"and it goes on");

    // ---- the keys and a press
    Say(Said(3, @"here") && gWindow.firstResponder != keys.web, @"it never takes the keys by itself");
    [gWindow makeFirstResponder:keys.web];
    Say(gWindow.firstResponder != keys.web, @"nor when it is given them with no press");
    Press(keys.web, NSEventTypeLeftMouseDown);
    Press(keys.web, NSEventTypeLeftMouseUp);
    BOOL came = Until(3, ^{ return (BOOL)(Said(3, @"again") != nil); });
    Say(came && [Said(3, @"pressed")[1] boolValue] && ![Said(3, @"again")[1] boolValue], @"a press is good for one thing alone");
    BOOL unpressed = YES;
    for (NSArray* each in gSaid[@1]) unpressed &= ![each[1] boolValue];
    Say(unpressed, @"and a click the app makes up is none");

    // ---- carried in or out, and the menu
    Say(!keys.web.registeredDraggedTypes.count && ![keys.web beginDraggingSessionWithItems:@[] event:[NSEvent new] source:(id)keys.web], @"nothing is dragged into it or out of it");
    NSMenu* menu = [[NSMenu alloc] init];
    for (NSString* name in @[ @"Copy", @"Paste", @"Reload", @"OpenLinkInNewWindow", @"DownloadLinkedFile", @"ShareMenu" ]) [menu addItemWithTitle:name action:nil keyEquivalent:@""].identifier = [@"WKMenuItemIdentifier" stringByAppendingString:name];
    [keys.web willOpenMenu:menu withEvent:[NSEvent new]];
    Say(menu.numberOfItems == 2, @"its menu has Copy and Paste alone");

    // ---- the wheel over it
    Under* chat = [[Under alloc] init];
    [[gApps valueForKey:@"wheel"] setUnder:chat];
    Wheel(large.web);
    Until(5, ^{ return (BOOL)(chat.turns == 1); });
    Say(chat.turns == 1, @"the wheel over one with nothing to scroll scrolls the chat");
    IntraPageAt* longer = Show(8, @"<div style='height:4000px'></div><script>addEventListener('scroll',function(){parent.postMessage({id:'scrolled'},'*')});parent.postMessage({id:'here'},'*')</script>", @[]);
    [[gApps valueForKey:@"wheel"] setUnder:chat];
    Until(10, ^{ return (BOOL)(Said(8, @"here") != nil); });
    Wait(0.3);
    chat.turns = 0;
    Wheel(longer.web);
    Until(5, ^{ return (BOOL)(Said(8, @"scrolled") != nil); });
    Say(Said(8, @"scrolled") && !chat.turns, @"and one that is longer than its room scrolls itself");

    // ---- one that loops for ever
    double worst = 0, most = 0;
    NSDate* end = [NSDate dateWithTimeIntervalSinceNow:20];
    while (!gIs[@2] || [gIs[@2] intValue] == SHELL_APP_CAME) {
      if (end.timeIntervalSinceNow < 0) break;
      double from = NSProcessInfo.processInfo.systemUptime, work = Worked();
      Wait(0.01);
      worst = MAX(worst, NSProcessInfo.processInfo.systemUptime - from);
      most = MAX(most, Worked() - work);
    }
    Say(Said(2, @"here") && [gIs[@2] intValue] == SHELL_APP_STOPPED && loops.web.URL == nil, @"one that loops for ever is stopped");
    Say(Said(7, @"here") && [gIs[@7] intValue] == SHELL_APP_STOPPED && floods.web.URL == nil && [gSaid[@7] count] <= 401, [NSString stringWithFormat:@"one that talks without end is stopped: %lu heard", (unsigned long)[gSaid[@7] count]]);
    // The time a busy Mac gives to others is not the app's doing: the work is counted alone, and a wait would be a long one.
    Say(most < 0.05 && worst < 1, [NSString stringWithFormat:@"and the window never waited for it: %.0f ms of work at the most, %.0f ms in all", most * 1000, worst * 1000]);
    // Out of sight a view may be slow to answer: it is not taken for one that loops.
    Say([gIs[@3] intValue] == SHELL_APP_CAME && [gIs[@4] intValue] == SHELL_APP_CAME, @"the others still stand");
    Say([gIs[@5] intValue] == SHELL_APP_CAME && back.web.URL, @"also the one that tried to load itself again");
    [gApps close];
  }
  return gFailed > 0;
}
