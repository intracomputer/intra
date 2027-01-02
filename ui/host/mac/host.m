// The Chromium side of the window. Chromium calls the shell ABI (gpui_shell_create and the rest, in
// abi.m); this view fills its window's content, above the pages. Blood UI draws in a view inside it
// (blood_mac_embed) and leaves a hole where the page shows. After each step host.m moves the page,
// then presents, so both land in one screen update.

#import "host.h"
#import <objc/runtime.h>

static NSMapTable<NSWindow*, IntraView*>* gViews;
IntraView* IntraViewIn(NSWindow* window) { return window ? [gViews objectForKey:window] : nil; }

// The window's glass under ours: drawn only, never hit.
@interface IntraGlass : NSVisualEffectView
@end
@implementation IntraGlass
- (NSView*)hitTest:(NSPoint)p { return nil; }
@end

// The folder Intra keeps everything in. None for a program that is no app, as a test's: it never looks there.
static NSString* Root(void) {
  if (!NSBundle.mainBundle.bundleIdentifier) return nil;
  NSString* root = [NSHomeDirectory() stringByAppendingPathComponent:@".intra"];
  for (NSString* one in NSProcessInfo.processInfo.arguments)
    for (NSString* flag in @[ @"--intra-root=", @"-intra-root=" ]) if ([one hasPrefix:flag]) root = [one substringFromIndex:flag.length];
  return root.absolutePath ? root : nil;
}

// Whether that folder has nothing of the person's: it isn't there, or holds only what the app and a hub that never
// got to serve leave (the hub's NOT_THEIRS). Asked before the hub is up, so in any doubt it has: a Mac with Intra on it
// never sees the first minutes' petals.
static BOOL Fresh(NSString* root) {
  if (!root) return NO;
  NSFileManager* files = NSFileManager.defaultManager;
  NSError* no = nil;
  // Not there itself, in a folder that is: a link to a disk that is away is in doubt.
  if (![files attributesOfItemAtPath:root error:&no]) return no.code == NSFileReadNoSuchFileError && [files fileExistsAtPath:root.stringByDeletingLastPathComponent];
  NSArray<NSString*>* there = [files contentsOfDirectoryAtPath:root error:NULL];
  if (!there) return NO;
  NSSet* ours = [NSSet setWithArray:@[ @"plugins", @"bin", @"hub", @"hub.lock", @"hub.log", @"hub.launched", @"trusted" ]];
  return [[NSSet setWithArray:there] isSubsetOfSet:ours];
}

@protocol IntraScripted
- (NSArray*)appleScriptWindows;
- (NSWindow*)nativeHandle;
- (NSString*)uniqueID;
- (NSString*)mode;
@end

// What the browser knows this window as, which it keeps for scripts; nil until it has it.
static id<IntraScripted> ScriptedOf(NSWindow* w) {
  id app = NSApp;
  if (!w || ![app respondsToSelector:@selector(appleScriptWindows)]) return nil;
  for (id<IntraScripted> one in [app appleScriptWindows])
    if ([one nativeHandle] == w) return one;
  return nil;
}

// A tile of black and white dots, the same every time: a space's grain.
static CGColorRef Speckle(void) {
  static CGColorRef speckle;
  if (speckle) return speckle;
  enum { SIDE = 128 };
  static uint8_t dots[SIDE * SIDE * 4];
  uint32_t seed = 2463534242u;
  for (int i = 0; i < SIDE * SIDE; i++) {
    seed ^= seed << 13, seed ^= seed >> 17, seed ^= seed << 5;
    uint8_t white = seed & 1 ? 255 : 0, cover = (seed >> 8) & 255;
    uint8_t* at = dots + i * 4;
    at[0] = at[1] = at[2] = white ? cover : 0;
    at[3] = cover;
  }
  NSBitmapImageRep* rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:SIDE pixelsHigh:SIDE bitsPerSample:8
      samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:SIDE * 4 bitsPerPixel:32];
  memcpy(rep.bitmapData, dots, sizeof dots);
  NSImage* tile = [[NSImage alloc] initWithSize:NSMakeSize(SIDE / 2, SIDE / 2)];
  rep.size = tile.size;
  [tile addRepresentation:rep];
  speckle = CGColorRetain([NSColor colorWithPatternImage:tile].CGColor);
  return speckle;
}

// Which way the keys come to a view while they are given to it.
static NSSelectionDirection gComing = NSDirectSelection;

@implementation IntraView {
  __weak NSWindow* _named;  // the window whose name the shell knows
  NSVisualEffectView* _glass;
  CALayer* _tint;        // the frame's tone over the glass, in the same mask
  float _tone[4];
  CAGradientLayer* _blend;  // a space's further colours, over the tone
  CALayer* _grain;          // and its grain
  float _ground[8];
  float _blended[4];
  IntraPlace _places[SHELL_PAGES_MOST];  // the pages that show, from the left
  size_t _shown;         // how many
  size_t _used;          // which one is in use: the last one that was, while something of ours is
  IntraPlace _before[SHELL_PAGES_MOST * 4];  // where pages stood in the last lists, the newest last
  double _since[SHELL_PAGES_MOST * 4];       // and until when
  size_t _past;
  unsigned _timer;       // bumped by every step, so an older timer is dropped
  dispatch_source_t _bell;  // the hub has something for us
  BOOL _quiet;              // and it is heard at the next beat (`rung`)
  __weak NSWindow* _watched;  // the window whose coming and going is told (`goes`), and whether it showed once
  BOOL _cameUp;
  BOOL _ticks;              // so is the time, which a light in the window waits for (`step`)
  IntraWebs* _webs;
  IntraSites* _sites;
  IntraApps* _apps;
  __weak NSView* _page;  // the page that has the window's keys, or had them last
  NSTimeInterval _tabbed;  // when Tab was pressed in our own parts, and nothing since
  NSSelectionDirection _tabs;  // which way it went
  NSArray<NSString*>* _aimed;  // where the hub is, for an interface made again
  NSString* _why;              // what the last fault said
  BOOL _heals;                 // it is looked at, once this turn is over
  CFRunLoopObserverRef _looks; // after each turn, whatever called into it
  unsigned _falls;             // how often in a row it stopped
  double _fell;                // and when it last did
}

- (BOOL)isFlipped { return YES; }

// The computer's own setting: a window's appearance is what its theme made it.
static bool Night(void) {
  return [[NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:@[ NSAppearanceNameAqua, NSAppearanceNameDarkAqua ]] isEqualToString:NSAppearanceNameDarkAqua];
}

// "Show scroll bars: always", or a mouse with no other way to scroll.
static bool BarsStay(void) { return NSScroller.preferredScrollerStyle == NSScrollerStyleLegacy; }

// `intra state` says which app this is: the sha its bundle was built from, and the app's own version and build.
static void TellAbout(uint64_t shell) {
  NSBundle* app = NSBundle.mainBundle;
  NSString* made = [NSString stringWithContentsOfFile:[app.resourcePath stringByAppendingPathComponent:@"intra/version"] encoding:NSUTF8StringEncoding error:NULL];
  const char* engine = ([made componentsSeparatedByString:@" "].firstObject ?: @"").UTF8String;
  NSString* version = [app objectForInfoDictionaryKey:@"CFBundleShortVersionString"];
  NSString* build = [app objectForInfoDictionaryKey:@"CFBundleVersion"];
  if (version && build && ![version isEqualToString:build]) version = [NSString stringWithFormat:@"%@ (%@)", version, build];
  const char* browser = (version ?: build ?: @"").UTF8String;
  shell_about(shell, (const uint8_t*)engine, strlen(engine), (const uint8_t*)browser, strlen(browser));
}

static void OnEvent(void* ctx) { [(__bridge IntraView*)ctx step]; }

- (instancetype)initIn:(NSView*)parent {
  if (!(self = [super initWithFrame:parent.bounds])) return nil;
  self.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
  _glass = [[IntraGlass alloc] initWithFrame:parent.bounds];
  _glass.autoresizingMask = self.autoresizingMask;
  _glass.material = NSVisualEffectMaterialUnderWindowBackground;
  _glass.blendingMode = NSVisualEffectBlendingModeBehindWindow;
  _glass.state = NSVisualEffectStateActive;
  _glass.wantsLayer = YES;
  _tint = [CALayer layer];
  _tint.frame = _glass.bounds;
  _tint.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
  [_glass.layer addSublayer:_tint];
  _blend = [CAGradientLayer layer];
  _grain = [CALayer layer];
  for (CALayer* one in @[ _blend, _grain ]) {
    one.frame = _tint.bounds;
    one.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
    one.hidden = YES;
    [_tint addSublayer:one];
  }
  [parent addSubview:_glass];
  [parent addSubview:self];
  if (!gViews) gViews = [NSMapTable weakToWeakObjectsMapTable];
  if (self.window) [gViews setObject:self forKey:self.window];
  [self rise];
  IntraWatchKeys(self.window);
  _surface = blood_mac_embed((__bridge void*)self, OnEvent, (__bridge void*)self);
  if (!_surface) return nil;
  [self open:Root()];
  _ours = (__bridge NSView*)blood_mac_nsview(_surface);
  _webs = [[IntraWebs alloc] initFor:self];
  _sites = [[IntraSites alloc] initFor:self];
  _apps = [[IntraApps alloc] initFor:self];
  [self registerForDraggedTypes:@[ NSPasteboardTypeFileURL ]];
  [self lookAfter];
  [self watchSeal];
  [self watchFull];
  [self watchPrompts];
  [NSNotificationCenter.defaultCenter addObserver:self selector:@selector(uncovered:) name:NSWindowDidChangeOcclusionStateNotification object:nil];
  [NSNotificationCenter.defaultCenter addObserver:self selector:@selector(scrollers:) name:NSPreferredScrollerStyleDidChangeNotification object:nil];
  [NSApp addObserver:self forKeyPath:@"effectiveAppearance" options:0 context:NULL];
  [self step];
  return self;
}

// The interface, which goes back to where `root` says the window was left.
- (void)open:(NSString*)root {
  const char* fonts = [NSBundle.mainBundle.resourcePath stringByAppendingPathComponent:@"fonts"].UTF8String;
  if (access(fonts, R_OK)) NSLog(@"The window's fonts are missing: %s", fonts);
  const char* kept = root.fileSystemRepresentation ?: "";
  _shell = shell_open(_surface, self.bounds.size.width, self.bounds.size.height, (const uint8_t*)fonts, strlen(fonts),
                      NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion, Night(), Fresh(root), (const uint8_t*)kept, strlen(kept));
  shell_bars(_shell, BarsStay());
  [self goes];
  TellAbout(_shell);
  [self listen];
}

// ---- A fault in the interface (a Blood trap) ends it and nothing else: Blood stops it at the library's edge, and from then on every
// call answers nothing. Its window stood still for good then, white. So it is looked at after each turn of the main loop, which is after
// whatever called into it, and in a step before anything is made of its answer: the last picture stays, and a new interface takes its
// place at once. What a fault said can only be read before the next call.
- (void)lookAfter {
  __weak IntraView* weak = self;
  _looks = CFRunLoopObserverCreateWithHandler(NULL, kCFRunLoopBeforeWaiting, true, 0, ^(CFRunLoopObserverRef o, CFRunLoopActivity a) {
    IntraView* v = weak;
    if (v && v->_shell && !v->_heals && [v stopped]) [v heal];
  });
  CFRunLoopAddObserver(CFRunLoopGetMain(), _looks, kCFRunLoopCommonModes);
}

// Whether nobody is there. So it is, too, for a call from inside another one: that is why it is asked again once this turn is over.
- (BOOL)stopped {
  if (blood_cdylib_last_trap()) _why = @(blood_last_trap_msg() ?: "");
  return shell_bell(_shell) < 0;
}

- (void)heal {
  if (_heals) return;
  _heals = YES;
  __weak IntraView* weak = self;
  dispatch_async(dispatch_get_main_queue(), ^{ [weak healNow]; });
}

- (void)healNow {
  _heals = NO;
  if (!_shell) return;
  if (![self stopped]) { [self step]; return; }
  double now = CACurrentMediaTime();
  _falls = _falls && now - _fell < 60 ? _falls + 1 : 1;
  _fell = now;
  [self tellFault];
  _why = nil;
  [self hear];
  if (_bell) dispatch_source_cancel(_bell);
  _bell = nil;
  if (_falls > 2) { [self giveUp]; return; }
  [self openAgain];
}

// Where it was left may be what stopped it: the second time in a row it opens without that.
- (void)openAgain {
  BOOL stays = _falls > 1;
  [self open:stays ? nil : Root()];
  if (!_shell) { [self giveUp]; return; }
  _named = nil;
  if (self.window.styleMask & NSWindowStyleMaskFullScreen) shell_full(_shell, YES);
  if (self.offScreen) shell_under(_shell, YES);
  shell_again(_shell, stays);
  if (_aimed) [self aim:_aimed[0].UTF8String token:_aimed[1].UTF8String app:_aimed[2].UTF8String];
  else [self step];
}

// For who mends it, in the one log there is. `trap` is what the tests of the app look for.
- (void)tellFault {
  NSString* said = [NSString stringWithFormat:@"The window's interface stopped (%u in a row) %@. %@", _falls, _falls > 2 ? @"and stays away until it is asked for" : @"and is made again", _why.length ? _why : @"trap: it left no word"];
  NSLog(@"%@", said);
  NSString* root = Root();
  if (!root) return;
  NSString* line = [NSString stringWithFormat:@"%@ %@\n", [NSISO8601DateFormatter.new stringFromDate:NSDate.date], said];
  FILE* log = fopen([root stringByAppendingPathComponent:@"hub.log"].fileSystemRepresentation, "a");
  if (!log) return;
  fputs(line.UTF8String, log);
  fclose(log);
}

- (void)giveUp {
  _shell = 0;
  NSAlert* alert = [NSAlert new];
  alert.messageText = @"This window keeps stopping";
  alert.informativeText = @"Intra tried to open it again and could not. Your chats and tabs are safe.";
  [alert addButtonWithTitle:@"Try Again"];
  [alert addButtonWithTitle:@"Quit Intra"];
  __weak IntraView* weak = self;
  [alert beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse pressed) {
    if (pressed == NSAlertSecondButtonReturn) [NSApp terminate:nil];
    else [weak openAgain];
  }];
}

- (void)listen {
  // A copy, closed when the source is done with it: the window closes its own at once.
  int bell = dup(shell_bell(_shell));
  if (bell < 0) return;
  _bell = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, bell, 0, dispatch_get_main_queue());
  __weak IntraView* weak = self;
  dispatch_source_set_event_handler(_bell, ^{ [weak rung]; });
  dispatch_source_set_cancel_handler(_bell, ^{ close(bell); });
  dispatch_resume(_bell);
}

// The hub has news. While the display beats it waits for the next one, so an agent's words and a scroll are one frame.
- (void)rung {
  if (_quiet || !blood_mac_at_beat(_surface)) { [self step]; return; }
  _quiet = YES;
  dispatch_suspend(_bell);
}
- (void)hear {
  if (!_quiet) return;
  _quiet = NO;
  dispatch_resume(_bell);
}

- (BOOL)aim:(const char*)url token:(const char*)token app:(const char*)app {
  if (!_shell || !url || !token) return NO;
  if (!app) app = "";
  _aimed = @[ @(url), @(token), @(app) ];
  BOOL ok = shell_aim(_shell, (const uint8_t*)url, strlen(url), (const uint8_t*)token, strlen(token), (const uint8_t*)app, strlen(app));
  [self step];
  return ok;
}

- (void)observeValueForKeyPath:(NSString*)path ofObject:(id)of change:(NSDictionary*)change context:(void*)ctx {
  if (!_shell) return;
  if (of == _watched) { [self goes]; if (!self.covered) [self step]; return; }
  shell_dusk(_shell, Night());
  [self step];
}

- (void)scrollers:(NSNotification*)note {
  if (!_shell) return;
  shell_bars(_shell, BarsStay());
  [self step];
}

- (void)close {
  uint64_t shell = _shell;
  if (_surface) [NSApp removeObserver:self forKeyPath:@"effectiveAppearance"];
  if (_looks) CFRunLoopObserverInvalidate(_looks), CFRelease(_looks);
  _looks = NULL;
  [self unseal];
  _shell = 0;
  _surface = 0;
  _timer++;
  [self hear];
  if (_bell) dispatch_source_cancel(_bell);
  _bell = nil;
  if (shell) shell_close(shell);
  [_webs close];
  [_sites close];
  [_apps close];
  [_glass removeFromSuperview];
  [self removeFromSuperview];
}

// Content, then glass, then ours, in the window's frame view: the window asks us first for every point,
// its own buttons stay above, and the pages Chromium attaches stay below. Chromium lays its window out
// again on frame and theme changes, so each step looks.
- (void)rise {
  NSWindow* w = self.window;
  NSView* content = w.contentView;
  NSView* frame = content.superview;
  if (!frame) return;
  if (w.opaque) w.opaque = NO;
  if (w.backgroundColor != NSColor.clearColor) w.backgroundColor = NSColor.clearColor;
  // AppKit gives the frame of some starts a double click of its own, which zooms under our buttons too: `mouseDown:` is it.
  for (NSGestureRecognizer* g in frame.gestureRecognizers)
    if ([g isKindOfClass:NSClickGestureRecognizer.class] && ((NSClickGestureRecognizer*)g).numberOfClicksRequired == 2 && g.enabled) g.enabled = NO;
  NSArray* all = frame.subviews;
  NSUInteger c = [all indexOfObjectIdenticalTo:content], g = [all indexOfObjectIdenticalTo:_glass], s = [all indexOfObjectIdenticalTo:self];
  if (g != NSNotFound && s != NSNotFound && g > c && s > g) return;
  [frame addSubview:_glass positioned:NSWindowAbove relativeTo:content];
  [frame addSubview:self positioned:NSWindowAbove relativeTo:_glass];
  // From the window: in the middle of a resize the content view may still have its old size. And last: a
  // new size is a step of ours, which looks here again.
  self.frame = _glass.frame = (NSRect){NSZeroPoint, [w contentRectForFrameRect:w.frame].size};
}

- (void)tellName {
  if (self.window == _named) return;
  id<IntraScripted> known = ScriptedOf(self.window);
  NSString* name = [known uniqueID];
  if (!name.length) return;
  _named = self.window;
  shell_called(_shell, (const uint8_t*)name.UTF8String, strlen(name.UTF8String), [[known mode] isEqualToString:@"incognito"]);
}

- (void)step {
  if (!_shell) return;
  if ([self stopped]) { [self heal]; return; }
  [self hear];
  if (_ticks) blood_ui_post_event(_surface, UI_INBOX_EV_TICK, 0, 0, 0);
  _ticks = NO;
  [self tellName];
  shell_tools(_shell, [self placeIn:SHELL_SLOT_PAGE] ? [self toolsIn:self.superview] : 0);
  ShellLook look = {0};
  double wait = shell_step(_shell, &look, SHELL_LOOK);
  // What a screen asked of the Mac and was told at once shows in this same frame.
  while (![self stopped] && [self serveFiles]) wait = shell_step(_shell, &look, SHELL_LOOK);
  if ([self stopped]) { [self heal]; return; }
  float tone[4];
  memcpy(tone, _tone, sizeof tone);
  NSAppearance* was = _glass.appearance;
  NSAppearanceName wears = look.dark ? NSAppearanceNameVibrantDark : NSAppearanceNameVibrantLight;
  if (![_glass.appearance.name isEqualToString:wears]) _glass.appearance = [NSAppearance appearanceNamed:wears];
  [self tone:look.tint];
  [self ground:look.ground];
  [self rise];
  double webs[SHELL_WEB_ROW * 32];
  size_t count = shell_webs(_shell, webs, sizeof webs / sizeof *webs);
  BOOL cut = [_webs place:webs count:count from:_shell];
  count = shell_sites(_shell, webs, sizeof webs / sizeof *webs);
  if ([_sites place:webs count:count from:_shell]) cut = YES;
  count = shell_apps(_shell, webs, sizeof webs / sizeof *webs);
  if ([_apps place:webs count:count from:_shell]) cut = YES;
  [_apps tellFrom:_shell];
  ShellPage pages[SHELL_PAGES_MOST];
  count = shell_web_pages(_shell, pages, SHELL_PAGES_MOST * SHELL_PAGE_ROW);
  [self setPlaces:pages count:count again:cut];
  // The glass and our side change in one screen update: while the Mac has no picture for the frame, neither does.
  if (shell_present(_shell)) {
    [self tone:tone];
    _glass.appearance = was;
    if (!self.offScreen && !self.covered) wait = 0.016;
  }
  if ([self stopped]) { [self heal]; return; }
  [self placeEdge];
  [self settleKeys];
  unsigned mine = ++_timer;
  if (wait < 0) return;
  __weak IntraView* weak = self;
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(wait * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
    IntraView* v = weak;
    if (!v || v->_timer != mine || !v->_surface) return;
    // While the display beats, as under a scroll, a light that moves on is in its next frame, and draws none between two.
    if (blood_mac_at_beat(v->_surface)) v->_ticks = YES;
    else blood_ui_post_event(v->_surface, UI_INBOX_EV_TICK, 0, 0, 0);
  });
}

// A window on no display has no display link: the drive calls this at 120 Hz in its place.
- (void)tick:(id)link {
  if (_surface && shell_moving(_shell)) blood_ui_post_event(_surface, UI_INBOX_EV_TICK, 0, 0, 0);
}

// A space's further colours over the tone, and its grain: how many colours, the second, the third, how strong the grain is.
- (void)ground:(const float*)ground {
  if (!memcmp(ground, _ground, sizeof _ground) && !memcmp(_tone, _blended, sizeof _tone)) return;
  memcpy(_ground, ground, sizeof _ground);
  memcpy(_blended, _tone, sizeof _tone);
  int n = (int)ground[0];
  CGColorSpaceRef linear = CGColorSpaceCreateWithName(kCGColorSpaceLinearSRGB);
  NSMutableArray* colors = [NSMutableArray array];
  const float* three[] = { _tone, ground + 1, ground + 4 };
  for (int i = 0; i < n && n > 1; i++)
    [colors addObject:CFBridgingRelease(CGColorCreate(linear, (CGFloat[]){three[i][0], three[i][1], three[i][2], _tone[3]}))];
  CGColorSpaceRelease(linear);
  [CATransaction begin];
  [CATransaction setDisableActions:YES];
  // From the top, and with a third across to the right side too. The gradient takes the tone's place, not more of the desktop's.
  _blend.colors = colors;
  _blend.startPoint = CGPointMake(n > 2 ? 0 : 0.5, 1);
  _blend.endPoint = CGPointMake(n > 2 ? 1 : 0.5, 0);
  _blend.hidden = n < 2;
  if (n > 1) _tint.backgroundColor = NULL;
  if (ground[7] > 0 && !_grain.contents) {
    _grain.backgroundColor = Speckle();
  }
  _grain.opacity = ground[7] * 0.14;
  _grain.hidden = ground[7] <= 0;
  [CATransaction commit];
}

- (void)tone:(const float*)tone {
  if ((_tint.backgroundColor || !_blend.hidden) && !memcmp(tone, _tone, sizeof _tone)) return;
  memcpy(_tone, tone, sizeof _tone);
  CGColorSpaceRef linear = CGColorSpaceCreateWithName(kCGColorSpaceLinearSRGB);
  CGColorRef color = CGColorCreate(linear, (CGFloat[]){tone[0], tone[1], tone[2], tone[3]});
  [CATransaction begin];
  [CATransaction setDisableActions:YES];
  _tint.backgroundColor = _blend.hidden ? color : NULL;
  _tint.zPosition = 1;
  [CATransaction commit];
  CGColorRelease(color);
  CGColorSpaceRelease(linear);
}

// `wide`: while the sidebar slides the page keeps the width it had and only moves, for each new width waits for the site to draw. Where it
// is narrower than the hole, Chromium shows its background.
- (void)setPlaces:(const ShellPage*)rows count:(size_t)count again:(BOOL)cut {
  IntraPlace places[SHELL_PAGES_MOST];
  memset(places, 0, sizeof places);
  size_t n = 0, used = SIZE_MAX, last = SIZE_MAX;
  for (size_t i = 0; i < count; i++) {
    const ShellPage* row = rows + i;
    NSRect r = NSIntersectionRect(NSIntegralRect(NSMakeRect(row->x, row->y, row->w, row->h)), self.bounds);
    if (NSIsEmptyRect(r)) continue;
    IntraPlace* p = &places[n];
    p->slot = (uint32_t)row->slot, p->tab = (int)row->tab, p->rect = r, p->round = row->round;
    p->wide = row->wide > 0 ? ceil(row->wide) : r.size.width;
    p->born = NSProcessInfo.processInfo.systemUptime;
    for (size_t j = 0; j < _shown; j++)
      if (_places[j].slot == p->slot) p->born = _places[j].born;
    if (row->used) used = n;
    if (_used < _shown && _places[_used].tab == p->tab) last = n;
    n++;
  }
  if (used == SIZE_MAX) used = last == SIZE_MAX ? 0 : last;
  BOOL moved = n != _shown || used != _used || memcmp(places, _places, sizeof places) || !_glass.layer.mask;
  // A window that grew with no page in it has new glass to show.
  if (!moved && !cut && NSEqualSizes(_glass.layer.mask.frame.size, _glass.bounds.size)) return;
  if (moved && n > 1 && _shown > 1) [self rememberPlaces];
  else if (n < 2) _past = 0;
  memcpy(_places, places, sizeof places);
  _shown = n;
  _used = used;
  [self cutGlass];
  if (n > 1)
    for (size_t i = 0; i < n; i++) if (places[i].born + kNew > NSProcessInfo.processInfo.systemUptime) { [self cutGlassIn:kNew]; break; }
  if (!moved || !self.tell) return;
  [self tellPages];
  [self settlePrompts];
}

// Chromium shows a page where we told it a frame or two late, and by then the glass is open there: beside another page, what showed
// through was that one. So of several pages that move the glass is open only where the page stood all the while, and wholly once
// they rest. One that is new beside another stays shut longer, until Chromium has had the time to lay it: open at once, it showed
// the page that stood there.
static const double kLate = 0.025, kNew = 0.05;
- (void)cutGlassIn:(double)secs {
  __weak IntraView* weak = self;
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)((secs + 0.005) * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{ [weak cutGlass]; });
}
- (void)rememberPlaces {
  double now = NSProcessInfo.processInfo.systemUptime;
  size_t most = sizeof _before / sizeof *_before, kept = 0;
  for (size_t i = 0; i < _past; i++)
    if (now - _since[i] < kLate && _past - i + _shown <= most) _before[kept] = _before[i], _since[kept++] = _since[i];
  for (size_t i = 0; i < _shown; i++) _before[kept] = _places[i], _since[kept++] = now;
  _past = kept;
  [self cutGlassIn:kLate];
}
- (NSRect)openAt:(size_t)at {
  NSRect r = _places[at].rect;
  double now = NSProcessInfo.processInfo.systemUptime;
  if (_shown > 1 && now - _places[at].born < kNew) return NSZeroRect;
  for (size_t i = 0; i < _past; i++) {
    if (_before[i].slot != _places[at].slot || now - _since[i] >= kLate) continue;
    // A page that only moved, laid as wide as before, has nothing to hide: narrowing the glass to where it was would
    // leave a dark band behind an edge that moves fast.
    if (_before[i].tab == _places[at].tab && _before[i].wide == _places[at].wide) continue;
    r = NSIntersectionRect(r, _before[i].rect);
  }
  return r;
}

// The glass shows everywhere but the pages, and rounds their corners.
- (void)cutGlass {
  CAShapeLayer* mask = [CAShapeLayer layer];
  mask.fillRule = kCAFillRuleEvenOdd;
  mask.frame = _glass.bounds;
  CGMutablePathRef path = CGPathCreateMutable();
  CGPathAddRect(path, NULL, _glass.bounds);
  for (size_t i = 0; i < _shown; i++) {
    NSRect r = [self openAt:i];
    if (NSIsEmptyRect(r)) continue;
    CGFloat round = MIN(_places[i].round, MIN(r.size.width, r.size.height) / 2);
    CGPathAddRoundedRect(path, NULL, CGRectMake(r.origin.x, _glass.bounds.size.height - NSMaxY(r), r.size.width, r.size.height), round, round);
  }
  [_webs cut:path height:_glass.bounds.size.height];
  [_sites cut:path height:_glass.bounds.size.height];
  [_apps cut:path height:_glass.bounds.size.height];
  mask.path = path;
  CGPathRelease(path);
  [CATransaction begin];
  [CATransaction setDisableActions:YES];
  _glass.layer.mask = mask;
  [CATransaction commit];
}
- (void)tellPages {
  if (!self.tell) return;
  NSMutableString* json = [NSMutableString stringWithFormat:@"{\"type\":\"pages\",\"used\":%zu,\"pages\":[", _used];
  for (size_t i = 0; i < _shown; i++) {
    NSRect r = _places[i].rect;
    [json appendFormat:@"%s{\"tab\":\"%d\",\"x\":%d,\"y\":%d,\"w\":%d,\"h\":%d}", i ? "," : "", _places[i].tab, (int)r.origin.x, (int)r.origin.y, (int)_places[i].wide, (int)r.size.height];
  }
  [json appendString:@"]}"];
  self.tell(self.tellCtx, json.UTF8String);
}
- (NSRect)hole { return _used < _shown ? _places[_used].rect : NSZeroRect; }
- (NSRect)holeOf:(int)tab {
  for (size_t i = 0; i < _shown; i++) if (_places[i].tab == tab) return _places[i].rect;
  return self.hole;
}
- (const IntraPlace*)placeIn:(uint32_t)slot {
  for (size_t i = 0; i < _shown; i++) if (_places[i].slot == slot) return &_places[i];
  return NULL;
}
- (const IntraPlace*)placeWith:(NSRect)r {
  for (size_t i = 0; i < _shown; i++) if (NSContainsRect(NSInsetRect(_places[i].rect, -2, -2), r)) return &_places[i];
  return NULL;
}
- (NSView*)glass { return _glass; }

- (void)setFrameSize:(NSSize)size {
  BOOL same = NSEqualSizes(size, self.frame.size);
  [super setFrameSize:size];
  if (same) return;
  [self step];
}

// ---- Presses: one owner. The page has a point unless something of ours is over it; hidden (a page in
// full screen), nothing is ours.

// Behind other windows, or the display sleeps: a frame that waits is asked for again once it shows.
- (BOOL)covered {
  NSWindow* w = self.window;
  return w && ((_cameUp && !w.visible) || (w.screen && !(w.occlusionState & NSWindowOcclusionStateVisible)));
}
- (void)uncovered:(NSNotification*)n {
  if (!_shell || n.object != self.window) return;
  [self goes];
  if (!self.covered) [self step];
}
// Each space has a window of its own, and the one the person is in is the only one that shows. One never shown yet draws already, so
// that it has its picture when it comes, but is not where they are.
- (void)goes {
  NSWindow* w = self.window;
  if (w.visible) _cameUp = YES;
  shell_unseen(_shell, self.covered);
  shell_away(_shell, w && (!w.visible || self.covered));
}
- (void)viewWillMoveToWindow:(NSWindow*)next {
  [super viewWillMoveToWindow:next];
  [_watched removeObserver:self forKeyPath:@"visible"];
  _watched = next;
  [next addObserver:self forKeyPath:@"visible" options:0 context:NULL];
}
- (void)viewDidMoveToWindow {
  [super viewDidMoveToWindow];
  if (_shell) [self goes];
}
- (BOOL)offScreen { return self.isHiddenOrHasHiddenAncestor; }
- (unsigned)at:(NSPoint)p { return _shell ? shell_at(_shell, p.x, p.y) : SHELL_AT_PAGE; }

- (NSView*)hitTest:(NSPoint)inParent {
  NSPoint p = [self convertPoint:inParent fromView:self.superview];
  if (self.offScreen || !NSPointInRect(p, self.bounds)) return nil;
  switch ([self at:p]) {
    case SHELL_AT_PAGE: return nil;
    case SHELL_AT_STRIP: return self;  // a bare press on the title strip
    default: return _ours;
  }
}

- (BOOL)acceptsFirstMouse:(NSEvent*)e { return YES; }
- (void)mouseDown:(NSEvent*)e {
  if (e.clickCount != 2) {
    [self.window performWindowDragWithEvent:e];
    return;
  }
  // What this Mac is set to do.
  NSString* does = [NSUserDefaults.standardUserDefaults stringForKey:@"AppleActionOnDoubleClick"];
  if ([does isEqualToString:@"None"]) return;
  if ([does isEqualToString:@"Minimize"]) [self.window performMiniaturize:self];
  else if (self.window.isZoomable) [self.window performZoom:self];
}

// ---- Keys: one owner (#2837). What has the focus in our scene has them, a page being one of the things that can: its view
// has them then, and ours for all else. Read after every step, at every change of first responder and before every key, so
// nothing else moves the keys.

// The page's place that `v` lies in whole, or NULL.
- (const IntraPlace*)placeOf:(NSView*)v { return [self placeWith:[self convertRect:v.bounds fromView:v]]; }
static BOOL IsPage(uint32_t slot) { return slot == SHELL_SLOT_PAGE || (slot >= SHELL_SLOT_PAGES && slot < SHELL_SLOT_PAGES_END); }

// The page that lies on `v`, smaller, when there is one.
static NSView* Held(NSView* root, NSView* v, NSRect all) {
  for (NSView* one in root.subviews) {
    if (one.hidden || one == v) continue;
    NSRect r = [one convertRect:one.bounds toView:nil];
    if ([one isKindOfClass:v.class] && !NSIsEmptyRect(r) && NSContainsRect(all, r) && !NSEqualRects(all, r)) return one;
    NSView* in = Held(one, v, all);
    if (in) return in;
  }
  return nil;
}

// Chromium's DevTools in the window: a page like any other, with the one it is about lying on it, smaller. It is neither
// ours nor that page: while it has the keys nobody takes them, and once it goes they are where they were.
- (NSView*)pageOn:(NSResponder*)r {
  if (![r isKindOfClass:NSView.class] || r == _ours || r == self.window.contentView) return nil;
  NSView* v = (NSView*)r;
  if (v.window != self.window || v.isHiddenOrHasHiddenAncestor || !v.acceptsFirstResponder || ![self placeOf:v]) return nil;
  return Held(self.superview, v, [v convertRect:v.bounds toView:nil]);
}
- (BOOL)isTools:(NSResponder*)r { return [self pageOn:r] != nil; }

// How much of the right side of the page in front they take: what stands in its corner stands beside them.
- (CGFloat)toolsIn:(NSView*)root {
  for (NSView* one in root.subviews) {
    if (one == self || one == _glass || one.hidden) continue;
    const IntraPlace* at = [self placeOf:one];
    NSView* page = at && at->slot == SHELL_SLOT_PAGE ? [self pageOn:one] : nil;
    CGFloat w = page ? NSMaxX([one convertRect:one.bounds toView:nil]) - NSMaxX([page convertRect:page.bounds toView:nil]) : [self toolsIn:one];
    if (w > 0) return w;
  }
  return 0;
}

- (NSView*)pageForKeys:(const IntraPlace*)place {
  if (!place) return nil;
  NSView* last = _page;
  if (last && last.window == self.window && !last.isHiddenOrHasHiddenAncestor && last.acceptsFirstResponder && (self.offScreen || [self placeOf:last] == place))
    return last;
  NSPoint middle = [self convertPoint:NSMakePoint(NSMidX(place->rect), NSMidY(place->rect)) toView:self.superview];
  for (NSView* below in self.superview.subviews.reverseObjectEnumerator) {
    if (below == self || below == _glass) continue;
    NSView* hit = [below hitTest:middle];
    if (hit.acceptsFirstResponder) return hit;
  }
  return nil;
}

- (void)settleKeys {
  [self giveKeys];
  if (!self.moving) [self settleSeal];
}

// The view that stands for `slot`. With none on screen the keys are ours: Chromium's empty view would swallow them.
- (NSView*)viewIn:(uint32_t)slot {
  if (!slot) return _ours;
  if (IsPage(slot)) return [self pageForKeys:[self placeIn:slot]] ?: _ours;
  return [_webs webAt:slot] ?: [_sites webAt:slot] ?: [_apps webAt:slot] ?: _ours;
}

- (void)giveKeys {
  if (!_shell || !self.window || self.moving) return;
  NSResponder* has = self.window.firstResponder;
  if (self.offScreen) {
    // A page in full screen hides us, and has them.
    NSView* page = has == _ours || has == self.window || has == self.window.contentView ? [self pageForKeys:_used < _shown ? &_places[_used] : NULL] : nil;
    if (page) [self give:page];
    return;
  }
  uint32_t slot = shell_keys(_shell);
  // The developer tools stand in the page's place and keep them, until something of ours takes them.
  if (slot && [self isTools:has]) return;
  NSView* to = [self viewIn:slot];
  if (has == to || (to != _ours && [has isKindOfClass:NSView.class] && [(NSView*)has isDescendantOf:to])) return;
  [self give:to];
}

// Taking them asks who has them again: given to the view that has them already, as in full screen from a split, that never
// ended and the app crashed. Nothing is given to who has it, nor while it is being given.
- (void)give:(NSView*)to {
  if (to == self.window.firstResponder) return;
  self.moving = YES;
  // A page asks the window which way the keys came, and starts at its first field or its last.
  BOOL byTab = to != _ours && NSProcessInfo.processInfo.systemUptime - _tabbed < 1;
  _tabbed = 0;
  gComing = byTab ? _tabs : NSDirectSelection;
  [self.window makeFirstResponder:to];
  gComing = NSDirectSelection;
  self.moving = NO;
}

// Every press is told here before it is heard.
- (void)noteTab:(NSEvent*)e {
  BOOL tab = e.type == NSEventTypeKeyDown && e.keyCode == 48 && self.window.firstResponder == _ours &&
             !(e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption));
  _tabbed = tab ? NSProcessInfo.processInfo.systemUptime : 0;
  _tabs = e.modifierFlags & NSEventModifierFlagShift ? NSSelectingPrevious : NSSelectingNext;
}

// Tab went out of the page: what comes after it in our own parts has the keys. A page in full screen has nothing beside it, and
// there Tab begins again at its other end. NO: it was not the page that has them.
- (BOOL)tabOut:(BOOL)back {
  if (!_shell || (!self.offScreen && !IsPage(shell_keys(_shell)))) return NO;
  if (!self.offScreen && shell_tab(_shell, back)) [self step];
  return YES;
}

- (void)tookKeys:(NSResponder*)r {
  if (r != _ours && [r isKindOfClass:NSView.class] && r != self.window.contentView && _shown &&
      (self.offScreen || [self placeOf:(NSView*)r]) && ![self isTools:r]) {
    _page = (NSView*)r;
    // The browser itself went to another page that shows: what we hold in focus follows, or the keys would go back to the one before.
    const IntraPlace* place = self.offScreen || self.moving ? NULL : [self placeOf:_page];
    if (place && shell_page_took(_shell, place->slot)) {
      __weak IntraView* weak = self;
      dispatch_async(dispatch_get_main_queue(), ^{ [weak step]; });
    }
  }
  [self settleKeys];
}

// AppKit may keep the release of a press: once no button is down, we hold none.
- (void)letGo {
  if (_shell && shell_let_go(_shell)) [self step];
}
// A press on a page gives it the focus, and with it the keys.
- (void)pageTakes:(NSPoint)inWindow {
  if (!_shell) return;
  if (self.offScreen) {
    shell_page_used(_shell);
    return;
  }
  NSPoint p = [self convertPoint:inWindow fromView:nil];
  if (shell_page_pressed(_shell, p.x, p.y)) [self step];
}
// A key goes to a page: what our own Undo was offered for is not the last thing the person did any more.
- (void)pageTyped {
  if (_shell && self.window.firstResponder != _ours) shell_page_used(_shell);
}
- (void)viewDidHide {
  [super viewDidHide];
  if (_shell) shell_under(_shell, YES);
  [self settleKeys];
}
- (void)viewDidUnhide {
  [super viewDidUnhide];
  if (_shell) shell_under(_shell, NO);
  [self step];
  [self backFromFullScreen];
}
@end

// ---- What the window hears before its views do

static IMP gSendEvent, gMakeFirstResponder, gPerformKeyEquivalent, gSetEnabled, gSetHidden, gSendAction, gNext, gPrevious, gDirection;

static void SendEvent(NSWindow* self, SEL sel, NSEvent* e) {
  IntraView* v = IntraViewIn(self);
  BOOL down = e.type == NSEventTypeLeftMouseDown;
  if (v && (down || e.type == NSEventTypeKeyDown)) [v noteTab:e];
  if (v && (down || e.type == NSEventTypeLeftMouseDragged || e.type == NSEventTypeLeftMouseUp)) v.held = e.type == NSEventTypeLeftMouseUp ? nil : e;
  if (v && (down || e.type == NSEventTypeRightMouseDown || e.type == NSEventTypeOtherMouseDown)) [v pageTakes:e.locationInWindow];
  if (v && (e.type == NSEventTypeKeyDown || e.type == NSEventTypeMouseMoved) && !(NSEvent.pressedMouseButtons & 1)) [v letGo];
  // Another page may stand there since the last step, and no key may go to one that is gone.
  if (v && e.type == NSEventTypeKeyDown) [v settleKeys];
  if (v && e.type == NSEventTypeKeyDown && !(e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl))) [v pageTyped];
  // AppKit gives our view the keys before it hears of the press that is why.
  BOOL ours = v && down && !v.moving && [self.contentView.superview hitTest:e.locationInWindow] == v.ours;
  if (ours) v.moving = YES;
  ((void (*)(id, SEL, NSEvent*))gSendEvent)(self, sel, e);
  if (v && e.type == NSEventTypeLeftMouseUp) [v released:e.locationInWindow];
  if (!ours) return;
  v.moving = NO;
  [v settleKeys];
}

// Ours in this window, or in the one it hangs on: a bubble, a dialog and a sheet each lie over one.
static IntraView* OursUnder(NSWindow* window) {
  while (window && !IntraViewIn(window)) window = window.parentWindow ?: window.sheetParent;
  return IntraViewIn(window);
}

// With no page on screen nothing of Chromium's acts on one, neither its window's own chords nor an item of its menu.
static BOOL PagesOff(NSWindow* window) {
  IntraView* v = OursUnder(window);
  return v.shell && !shell_pages(v.shell);
}

// One of the commands Chromium's menu bar sends, which it tells apart by their tags. Quit, Hide, editing and the window's own
// items are AppKit's actions and stay as they are.
static BOOL Commands(NSMenuItem* item) {
  return [item isKindOfClass:NSMenuItem.class] &&
         ([NSStringFromSelector(item.action) hasPrefix:@"commandDispatch"] || item.action == NSSelectorFromString(@"showPreferences:") ||
          item.action == NSSelectorFromString(@"orderFrontStandardAboutPanel:"));
}

// The key an item tells of is the one that does it where the person is, or none (`app.menu_key_here`). One Intra has no use for goes.
static void Keyed(NSMenuItem* item, uint64_t shell) {
  BOOL runs = Commands(item);
  NSString* was = item.keyEquivalent.lowercaseString;
  if ((!runs && !was.length && !item.submenu) || item.action == @selector(toggleFullScreen:)) return;
  NSEventModifierFlags f = item.keyEquivalentModifierMask;
  BOOL shift = (f & NSEventModifierFlagShift) || ![item.keyEquivalent isEqualToString:was];
  // A menu writes the key over Return as 8, and a press of it is 127.
  unichar c = was.length ? [was characterAtIndex:0] : 0;
  uint32_t mods = (f & NSEventModifierFlagCommand ? 1 : 0) | (shift ? 2 : 0) | (f & NSEventModifierFlagOption ? 4 : 0) | (f & NSEventModifierFlagControl ? 8 : 0);
  int32_t key = c == 8 ? 127 : c;
  int64_t now = shell_menu_key(shell, item.tag, runs, key, mods);
  if (now < 0) item.hidden = YES;
  else if (now == 0) { if (was.length) item.keyEquivalent = @""; }
  else if (now != ((int64_t)mods << 32) + key) {
    unichar k = (now & 0xffffffff) == 127 ? 8 : now & 0xffff;
    uint32_t m = (uint32_t)(now >> 32);
    item.keyEquivalent = [NSString stringWithCharacters:&k length:1];
    item.keyEquivalentModifierMask = (m & 1 ? NSEventModifierFlagCommand : 0) | (m & 2 ? NSEventModifierFlagShift : 0) |
                                     (m & 4 ? NSEventModifierFlagOption : 0) | (m & 8 ? NSEventModifierFlagControl : 0);
  }
}

// Our word for an item (`app.MENU`), and its key in the window `shell`, or in none (0).
static void Named(NSMenuItem* item, uint64_t shell) {
  uint8_t word[64];
  size_t n = shell_menu_title(item.tag, word, sizeof word);
  NSString* title = n && n <= sizeof word ? [[NSString alloc] initWithBytes:word length:n encoding:NSUTF8StringEncoding] : nil;
  if (title && ![item.title isEqualToString:title]) item.title = title;
  Keyed(item, shell);
}

// What the window does itself can be picked when its key would do it, and the rest while a page is on screen. Close Tab (34015)
// is never for what lies over a tab: from AppKit's file picker its Cmd-W would close the tab behind.
static void SetEnabled(NSMenuItem* self, SEL sel, BOOL on) {
  NSWindow* key = NSApp.keyWindow ?: NSApp.mainWindow;
  IntraView* v = OursUnder(key);
  if (v.shell && Commands(self)) {
    if (self.tag == 34015 && !IntraViewIn(key)) on = NO;
    else if (shell_menu_ours(self.tag)) on = shell_menu(v.shell, self.tag, false);
    // Close Window (34012) is the window's, whatever it shows.
    else if (self.tag != 34012 && PagesOff(key)) on = NO;
  }
  // Chromium writes some of its titles anew each time a menu opens, and shows what it hid.
  if (self.menu && Commands(self)) Named(self, v.shell);
  ((void (*)(id, SEL, BOOL))gSetEnabled)(self, sel, on);
}

// What Intra took away stays away: Chromium shows its menu of profiles anew whenever it has filled it.
static void SetHidden(NSMenuItem* self, SEL sel, BOOL on) {
  if (!on && self.menu && shell_menu_key(0, self.tag, Commands(self), 0, 0) < 0) on = YES;
  ((void (*)(id, SEL, BOOL))gSetHidden)(self, sel, on);
}

// An item of the menu bar does what its key does (`shell_menu`). With no window of ours it is Chromium's.
static BOOL SendAction(NSApplication* self, SEL sel, SEL action, id to, id from) {
  NSWindow* key = self.keyWindow ?: self.mainWindow;
  IntraView* v = OursUnder(key);
  if (v.shell && [from isKindOfClass:NSMenuItem.class] && Commands(from) && ((NSMenuItem*)from).menu && shell_menu_ours([from tag])) {
    [v picksItem:[from tag]];
    return YES;
  }
  return ((BOOL (*)(id, SEL, SEL, id, id))gSendAction)(self, sel, action, to, from);
}

// The keys Chromium's menu bar tells of are the window's own (`shell_menu_key`). A command it has twice in one menu stands there once.
static void TellKeys(NSMenu* menu) {
  NSMutableSet* had = [NSMutableSet set];
  for (NSMenuItem* item in menu.itemArray) {
    if (item.submenu) TellKeys(item.submenu);
    BOOL runs = Commands(item);
    if (runs && !item.hidden) {
      if ([had containsObject:@(item.tag)]) item.hidden = YES;
      [had addObject:@(item.tag)];
    }
    if (runs) Named(item, 0);
    else Keyed(item, 0);
  }
  // Where all between two lines went away, one line stays.
  BOOL line = YES;
  for (NSMenuItem* item in menu.itemArray) {
    if (item.hidden) continue;
    if (line && item.separatorItem) item.hidden = YES;
    line = item.separatorItem;
  }
}

static NSMenuItem* ItemOf(NSMenu* menu, NSInteger tag) {
  for (NSMenuItem* item in menu.itemArray) {
    if (item.tag == tag) return item;
    NSMenuItem* in = item.submenu ? ItemOf(item.submenu, tag) : nil;
    if (in) return in;
  }
  return nil;
}

// The items Chromium's menu bar has not, each under its neighbour (`app.MENU`).
static void AddOurs(NSMenu* bar) {
  int64_t tag;
  for (uint32_t at = 0; (tag = shell_menu_item(at)); at++) {
    NSMenuItem* over = shell_menu_after(tag) ? ItemOf(bar, shell_menu_after(tag)) : nil;
    if (!over || ItemOf(bar, tag)) continue;
    NSMenuItem* item = [[NSMenuItem alloc] initWithTitle:@"" action:NSSelectorFromString(@"commandDispatch:") keyEquivalent:@""];
    item.tag = tag;
    [over.menu insertItem:item atIndex:[over.menu indexOfItem:over] + 1];
  }
}

// A window of Chromium's own over ours has the keys: a permission or sign-in bubble, an extension's popup, a page's dialog.
// Chromium leaves Cmd-W there to its menu bar, whose Close Tab goes on to the window under it and closes a tab nobody meant.
// Here it is Escape, on which each of them closes by its own way, and alone. A window that hangs on none of ours is no such
// thing and keeps Chromium's Cmd-W, which closes it: DevTools undocked, a page's
// popup window. Picture in Picture has none, there as in Chromium.
static BOOL ClosesOver(NSWindow* self, NSEvent* e) {
  NSEventModifierFlags held = e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption | NSEventModifierFlagShift);
  if (e.type != NSEventTypeKeyDown || held != NSEventModifierFlagCommand || IntraViewIn(self) || !OursUnder(self)) return NO;
  if (![[e charactersByApplyingModifiers:0] isEqualToString:@"w"]) return NO;
  if (!e.isARepeat)
    [self sendEvent:[NSEvent keyEventWithType:NSEventTypeKeyDown location:e.locationInWindow modifierFlags:0 timestamp:e.timestamp
                                 windowNumber:self.windowNumber context:nil characters:@"\x1b" charactersIgnoringModifiers:@"\x1b" isARepeat:NO keyCode:53]];
  return YES;
}

// AppKit asks the window here before any menu or view hears a chord.
static BOOL PerformKeyEquivalent(NSWindow* self, SEL sel, NSEvent* e) {
  if (ClosesOver(self, e)) return YES;
  if (e.type == NSEventTypeKeyDown && [IntraViewIn(self) takesChord:e]) return YES;
  // AppKit offers Escape here too. A plain key is its owner's: Chromium's window has an Escape of its own, for a find bar nobody
  // sees, and took the first one after a start from our menu.
  IntraView* v = IntraViewIn(self);
  [v settleKeys];
  if (v && self.firstResponder == v.ours && !(e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption))) return NO;
  // One that is not ours is the page's: Paste and Cut change what is in it.
  if (e.type == NSEventTypeKeyDown && (e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl))) [IntraViewIn(self) pageTyped];
  // Plain AppKit's answer in place of Chromium's, which would close or change a tab nobody sees.
  if (PagesOff(self)) return ((BOOL (*)(id, SEL, NSEvent*))class_getMethodImplementation(NSWindow.class, sel))(self, sel, e);
  return ((BOOL (*)(id, SEL, NSEvent*))gPerformKeyEquivalent)(self, sel, e);
}

static BOOL MakeFirstResponder(NSWindow* self, SEL sel, NSResponder* r) {
  // The view that loses the keys says so before the window's answer changes, and that is a step of ours:
  // the owner is settled once the move is over, never inside it.
  IntraView* v = IntraViewIn(self);
  BOOL outer = v.moving;
  v.moving = YES;
  BOOL ok = ((BOOL (*)(id, SEL, NSResponder*))gMakeFirstResponder)(self, sel, r);
  v.moving = outer;
  if (ok) [v tookKeys:r];
  return ok;
}

// Chromium asks for the next view once Tab has gone past a page's last field, and the first is in no loop of AppKit's.
static void NextKeyView(NSWindow* self, SEL sel, NSView* from) {
  if (![IntraViewIn(self) tabOut:NO]) ((void (*)(id, SEL, NSView*))gNext)(self, sel, from);
}
static void PreviousKeyView(NSWindow* self, SEL sel, NSView* from) {
  if (![IntraViewIn(self) tabOut:YES]) ((void (*)(id, SEL, NSView*))gPrevious)(self, sel, from);
}
static NSSelectionDirection Direction(NSWindow* self, SEL sel) {
  return gComing != NSDirectSelection && IntraViewIn(self) ? gComing : ((NSSelectionDirection (*)(id, SEL))gDirection)(self, sel);
}

// On this class only: a method it inherits gets an override there, so every window of AppKit's own keeps
// NSWindow's.
IMP IntraHook(Class cls, SEL sel, IMP to) {
  Method m = class_getInstanceMethod(cls, sel);
  IMP from = method_getImplementation(m);
  if (class_addMethod(cls, sel, to, method_getTypeEncoding(m))) return from;
  return method_setImplementation(m, to);
}

void IntraWatchKeys(NSWindow* window) {
  static BOOL done;
  if (done || !window) return;
  done = YES;
  gSendEvent = IntraHook(object_getClass(window), @selector(sendEvent:), (IMP)SendEvent);
  // This one on Chromium's class for all its windows, which its bubbles are of too (`ClosesOver`).
  Class all = object_getClass(window);
  while (class_getSuperclass(all) != NSWindow.class && [class_getSuperclass(all) isSubclassOfClass:NSWindow.class]) all = class_getSuperclass(all);
  gPerformKeyEquivalent = IntraHook(all, @selector(performKeyEquivalent:), (IMP)PerformKeyEquivalent);
  gSetEnabled = IntraHook(NSMenuItem.class, @selector(setEnabled:), (IMP)SetEnabled);
  gSetHidden = IntraHook(NSMenuItem.class, @selector(setHidden:), (IMP)SetHidden);
  gMakeFirstResponder = IntraHook(object_getClass(window), @selector(makeFirstResponder:), (IMP)MakeFirstResponder);
  gNext = IntraHook(object_getClass(window), @selector(selectNextKeyView:), (IMP)NextKeyView);
  gPrevious = IntraHook(object_getClass(window), @selector(selectPreviousKeyView:), (IMP)PreviousKeyView);
  gDirection = IntraHook(object_getClass(window), @selector(keyViewSelectionDirection), (IMP)Direction);
  gSendAction = IntraHook(object_getClass(NSApp), @selector(sendAction:to:from:), (IMP)SendAction);
  IntraWatchPrompts(object_getClass(window));
  AddOurs(NSApp.mainMenu);
  TellKeys(NSApp.mainMenu);
}
