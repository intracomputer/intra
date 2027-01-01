// A plain window in Chromium's place: it loads the library, hands it the content view, and uses it the
// way a person does. Off every display, never key, never in front. Events are handed to this window
// only, never to the system. What it reads back is what a person or VoiceOver gets: pictures, spoken
// names, who holds the keys, and where the page is.
//
//   ui/host/try/run.sh <library> <folder for pictures>

#import <WebKit/WebKit.h>
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#include <dlfcn.h>
#include "away.h"
#include "drop.h"
#include "../../stories/mac/keyboard.h"
extern void HoldFront(void), StayBehind(void);  // front.h, as a library beside this program

static int gFailed;
static void Say(BOOL ok, NSString* what) {
  printf("%s %s\n", ok ? "ok  " : "FAIL", what.UTF8String);
  if (!ok) gFailed++;
}

// The web page's stand-in: takes presses and keys, and remembers them. What it is asked with Command or Control held is a chord.
@interface Page : NSView
@property(nonatomic) int presses;
@property(nonatomic, strong) NSMutableString *typed, *chords;
@property(nonatomic) BOOL crashed;
@end
@implementation Page
- (BOOL)acceptsFirstResponder { return !_crashed; }
- (BOOL)acceptsFirstMouse:(NSEvent*)e { return YES; }  // as Chromium's page view answers
- (void)mouseDown:(NSEvent*)e { _presses++; [self.window makeFirstResponder:self]; }
- (instancetype)initWithFrame:(NSRect)r {
  if ((self = [super initWithFrame:r])) _typed = [NSMutableString string], _chords = [NSMutableString string];
  return self;
}
- (void)keyDown:(NSEvent*)e {
  BOOL chord = e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl);
  [chord ? _chords : _typed appendString:e.charactersIgnoringModifiers];
}
- (void)drawRect:(NSRect)r { [NSColor.systemTealColor setFill]; NSRectFill(self.bounds); }
@end

// The window's own view under the pages. What Chromium draws there by itself, as Reload on a page that crashed, has the keys through
// it: it takes them when Chromium gives them, never by a press (bridged_content_view.mm).
@interface Beneath : Page
@end
@implementation Beneath
- (BOOL)acceptsFirstResponder { return self.window.firstResponder == self; }
- (void)mouseDown:(NSEvent*)e {}
- (void)drawRect:(NSRect)r {}
@end

// A window of Chromium's: a chord of its menu bar is left to that, and any other goes on to the window it hangs on
// (command_dispatcher.mm, chrome_command_dispatcher_delegate.mm). Ours is of a class made from it (browser_native_widget_window_mac.h).
@interface Chromes : NSWindow
@end
@implementation Chromes
- (BOOL)performKeyEquivalent:(NSEvent*)e {
  if ([super performKeyEquivalent:e]) return YES;
  for (NSMenuItem* menu in NSApp.mainMenu.itemArray)
    for (NSMenuItem* item in menu.submenu.itemArray)
      if ([item.keyEquivalent isEqualToString:e.charactersIgnoringModifiers] && (e.modifierFlags & NSEventModifierFlagCommand)) return NO;
  return [self.parentWindow performKeyEquivalent:e];
}
@end
@interface Browser : Chromes
@end
@implementation Browser
@end
// Chromium has a name for each of its windows, which its tabs say too, and tells it to a script that asks the app (host.m, ScriptedOf).
// Here they are "1" and "2"; hub.py has tabs of both.
@interface Scripted : NSObject
@property(weak) NSWindow* nativeHandle;
@property(copy) NSString* uniqueID;
@property(copy) NSString* mode;
@end
@implementation Scripted
@end
static NSMutableArray<Scripted*>* gScripted;
static NSArray* ScriptWindows(id app, SEL sel) { return gScripted; }
static void Called(NSWindow* w, NSString* name) {
  if (!gScripted) {
    gScripted = [NSMutableArray array];
    class_addMethod(NSApplication.class, sel_registerName("appleScriptWindows"), (IMP)ScriptWindows, "@@:");
  }
  Scripted* one = [Scripted new];
  one.nativeHandle = w;
  one.uniqueID = name;
  one.mode = @"normal";
  [gScripted addObject:one];
}
static NSWindow* MakeBrowser(void) {
  NSWindow* w = [[Browser alloc] initWithContentRect:NSMakeRect(-20000, -20000, 1200, 800)
                                           styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable | NSWindowStyleMaskFullSizeContentView
                                             backing:NSBackingStoreBuffered defer:NO];
  w.releasedWhenClosed = NO;
  w.contentView = [[Beneath alloc] initWithFrame:w.contentView.bounds];
  w.contentView.wantsLayer = YES;
  return w;
}

static NSString* gField = @"Folder name";  // the field a folder is named in, by its spoken name
static NSWindow* gWindow;
static Page* gPage;
static NSRect gHole;  // from the top left, as the library reports it
static int gMoves;

static void OnTell(void* ctx, const char* json) {
  int used, tab, x = 0, y = 0, w = 0, h = 0;
  // One page, or none: `]` where it would be.
  if (sscanf(json, "{\"type\":\"pages\",\"used\":%d,\"pages\":[{\"tab\":\"%d\",\"x\":%d,\"y\":%d,\"w\":%d,\"h\":%d}", &used, &tab, &x, &y, &w, &h) < 1) return;
  gHole = NSMakeRect(x, y, w, h);
  gMoves++;
  gPage.frame = NSMakeRect(x, gWindow.contentView.bounds.size.height - y - h, w, h);
}

static void Wait(double s) { [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:s]]; }
static NSPoint At(double x, double y) { return NSMakePoint(x, gWindow.contentView.bounds.size.height - y); }
static double Now(void) { return NSProcessInfo.processInfo.systemUptime; }

// The modifier keys held during a press.
static NSEventModifierFlags gHeld;
static void Mouse(NSEventType t, double x, double y, int clicks) {
  [gWindow sendEvent:[NSEvent mouseEventWithType:t location:At(x, y) modifierFlags:gHeld timestamp:Now() windowNumber:gWindow.windowNumber
                                         context:nil eventNumber:0 clickCount:clicks pressure:1]];
}
static void Press(double x, double y) { Mouse(NSEventTypeLeftMouseDown, x, y, 1); Mouse(NSEventTypeLeftMouseUp, x, y, 1); Wait(0.05); }
// The window server tells a view of a moved pointer by its tracking area, which an event of ours does not go through.
static void Hover(double x, double y) {
  [[gWindow.contentView.superview hitTest:At(x, y)] mouseMoved:[NSEvent mouseEventWithType:NSEventTypeMouseMoved location:At(x, y) modifierFlags:0
      timestamp:Now() windowNumber:gWindow.windowNumber context:nil eventNumber:0 clickCount:0 pressure:0]];
}
// A press anywhere: this window's own title bar lies over our header and would keep it, which Chromium's does not have.
static void Tap(double x, double y) {
  NSView *root = gWindow.contentView.superview, *on = [root hitTest:At(x, y)];
  if (![on.className containsString:@"Titlebar"]) return Press(x, y);
  for (NSView* v in root.subviews) {
    NSView* hit = v == gWindow.contentView || [v.className containsString:@"Titlebar"] ? nil : [v hitTest:At(x, y)];
    if (hit) on = hit;
  }
  for (int up = 0; up < 2; up++) {
    NSEvent* e = [NSEvent mouseEventWithType:up ? NSEventTypeLeftMouseUp : NSEventTypeLeftMouseDown location:At(x, y) modifierFlags:0
                                   timestamp:Now() windowNumber:gWindow.windowNumber context:nil eventNumber:0 clickCount:1 pressure:1];
    if (up) [on mouseUp:e]; else [on mouseDown:e];
  }
  Wait(0.05);
}
// A key by its name or its character, pressed as a hand does it (keyboard.h). NO when this keyboard has none.
static BOOL Key(NSString* name) {
  unsigned short code;
  NSEventModifierFlags held;
  if (!KbNamed(name, &code, &held)) return NO;
  KbPress(gWindow, held, code);
  return YES;
}
// A chord. Answers whether the window took it, before any menu or view heard of it.
static BOOL Chord(NSString* name, NSEventModifierFlags with) {
  unsigned short code;
  NSEventModifierFlags held;
  BOOL took = KbNamed(name, &code, &held) && KbPress(gWindow, held | with, code) == KbByWindow;
  Wait(0.4);
  return took;
}

// Everything VoiceOver can read of ours, one "name = value (x y w h)" a line, from the top left.
static void Read(id e, NSMutableString* out) {
  id value = [e accessibilityValue];
  // A button is spoken by its title, plain text by its value, a field by its label.
  NSString* name = [e accessibilityLabel] ?: [e accessibilityTitle] ?: ([value isKindOfClass:NSString.class] ? value : nil);
  if (name.length) {
    NSRect r = [gWindow convertRectFromScreen:[e accessibilityFrame]];
    [out appendFormat:@"%@ = %@ (%.0f %.0f %.0f %.0f)\n", name, value ?: @"", r.origin.x,
                      gWindow.contentView.bounds.size.height - NSMaxY(r), r.size.width, r.size.height];
  }
  for (id kid in [e accessibilityChildren]) Read(kid, out);
}
static NSString* Name(id v) { return v ? NSStringFromClass([v class]) : @"nothing"; }
static NSString* Holder(void) { return Name(gWindow.firstResponder); }
static NSView* Under(double x, double y) { return [gWindow.contentView.superview hitTest:At(x, y)]; }
static NSView* gOurs;
@interface NSView (Host)
- (void)tick:(id)link;  // host.m's
@end
static NSString* Spoken(void) {
  NSMutableString* s = [NSMutableString string];
  Read(gOurs, s);
  return s;
}
static NSView* Ours(NSView* v) {
  if ([NSStringFromClass(v.class) isEqualToString:@"UiEmbeddedMetalView"]) return v;
  for (NSView* kid in v.subviews) { NSView* f = Ours(kid); if (f) return f; }
  return nil;
}
static BOOL Place(NSString* name, NSRect* out) {
  for (NSString* line in [Spoken() componentsSeparatedByString:@"\n"]) {
    if (![line hasPrefix:[name stringByAppendingString:@" = "]]) continue;
    double x, y, w, h;
    NSRange open = [line rangeOfString:@"(" options:NSBackwardsSearch];
    if (sscanf([line substringFromIndex:open.location].UTF8String, "(%lf %lf %lf %lf)", &x, &y, &w, &h) != 4) return NO;
    *out = NSMakeRect(x, y, w, h);
    return YES;
  }
  return NO;
}
static BOOL Middle(NSString* name, NSPoint* out) {
  NSRect at;
  if (!Place(name, &at)) return NO;
  *out = NSMakePoint(NSMidX(at), NSMidY(at));
  return YES;
}
// A row of the sidebar, which has more than it shows: rolled down to it, as a hand does.
static void Roll(double by) {
  CGEventRef e = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitPixel, 1, by);
  CGEventSetLocation(e, CGPointMake(100, NSScreen.screens.firstObject.frame.size.height - 300));
  [gOurs scrollWheel:[NSEvent eventWithCGEvent:e]];
  CFRelease(e);
  Wait(0.1);
}
static BOOL Reach(NSString* name, NSPoint* out) {
  Roll(9000);
  for (int i = 0; i < 20; i++, Roll(-300))
    if (Middle(name, out) && out->y > 100 && out->y < gWindow.contentView.bounds.size.height - 120) {
      for (NSPoint was = NSZeroPoint; !NSEqualPoints(was, *out);) was = *out, Wait(0.15), Middle(name, out);  // the list glides on after the hand
      return YES;
    }
  return NO;
}

// What the window server shows of the window, not what the library says it drew: how many colours our
// side has. Text on it makes dozens; a blank side has one.
static int Colours(NSString* png) {
  static CGImageRef (*capture)(CGRect, uint32_t, uint32_t, uint32_t);
  if (!capture) capture = dlsym(RTLD_DEFAULT, "CGWindowListCreateImage");
  CGImageRef img = capture ? capture(CGRectNull, kCGWindowListOptionIncludingWindow, (uint32_t)gWindow.windowNumber, 1 | 1 << 4) : NULL;
  if (!img) return 0;
  NSBitmapImageRep* rep = [[NSBitmapImageRep alloc] initWithCGImage:img];
  CGImageRelease(img);
  [[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:png atomically:YES];
  NSMutableSet* seen = [NSMutableSet set];
  double scale = rep.pixelsWide / gWindow.frame.size.width;
  for (int y = 100 * scale; y < rep.pixelsHigh - 20; y += 1)
    for (int x = 10 * scale; x < 120 * scale; x += 2) {
      NSUInteger px[5] = {0};
      [rep getPixel:px atX:x y:y];
      [seen addObject:@(px[0] << 16 | px[1] << 8 | px[2])];
    }
  return (int)seen.count;
}

// Types where the keyboard is, an accent by its dead key. A "|" is Return.
static void Type(NSString* words) {
  for (NSUInteger i = 0; i < words.length; i++) {
    NSString* c = [words substringWithRange:NSMakeRange(i, 1)];
    if ([c isEqualToString:@"|"]) Key(@"return");
    else {
      NSArray<NSNumber*>* strokes = KbStrokes(c);
      if (!strokes) Say(NO, [@"this keyboard types " stringByAppendingString:c]);
      for (NSNumber* one in strokes) KbPress(gWindow, KbHeld(one.unsignedLongValue), KbCode(one.unsignedLongValue));
    }
    Wait(0.02);
  }
}

// What the window server shows of `r`, as one number.
static uint64_t Seen(NSRect r) {
  static CGImageRef (*capture)(CGRect, uint32_t, uint32_t, uint32_t);
  if (!capture) capture = dlsym(RTLD_DEFAULT, "CGWindowListCreateImage");
  CGImageRef img = capture ? capture(CGRectNull, kCGWindowListOptionIncludingWindow, (uint32_t)gWindow.windowNumber, 1 | 1 << 4) : NULL;
  if (!img) return 0;
  double scale = CGImageGetWidth(img) / gWindow.frame.size.width;
  CGImageRef part = CGImageCreateWithImageInRect(img, CGRectMake(r.origin.x * scale, r.origin.y * scale, r.size.width * scale, r.size.height * scale));
  CFDataRef bytes = part ? CGDataProviderCopyData(CGImageGetDataProvider(part)) : NULL;
  uint64_t h = 14695981039346656037u;
  if (bytes) for (CFIndex i = 0, n = CFDataGetLength(bytes); i < n; i++) h = (h ^ CFDataGetBytePtr(bytes)[i]) * 1099511628211u;
  if (bytes) CFRelease(bytes);
  CGImageRelease(part);
  CGImageRelease(img);
  return h;
}

// What each page in the chat holds (webs.m), by its own word: a window off every display shows no page to the window server.
static void Pages(NSView* at, NSString* dir) {
  static int n;
  for (NSView* sub in at.subviews) Pages(sub, dir);
  if (![at isKindOfClass:WKWebView.class]) return;
  WKWebView* web = (WKWebView*)at;
  for (double from = Now(); web.loading && Now() - from < 5;) Wait(0.05);
  __block int done = 0;
  __block NSString* words = nil;
  NSString* file = [dir stringByAppendingFormat:@"/page-%d.png", ++n];
  [web evaluateJavaScript:@"document.body.innerText+' · '+document.querySelectorAll('svg').length+' drawing'" completionHandler:^(id said, NSError* no) { words = said ?: no.localizedDescription; done++; }];
  [web takeSnapshotWithConfiguration:nil completionHandler:^(NSImage* img, NSError* no) {
    NSBitmapImageRep* rep = img ? [[NSBitmapImageRep alloc] initWithData:img.TIFFRepresentation] : nil;
    [[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:file atomically:YES];
    done++;
  }];
  for (double from = Now(); done < 2 && Now() - from < 5;) Wait(0.05);
  NSRect r = [web convertRect:web.bounds toView:nil];
  Say(words.length > 0, [NSString stringWithFormat:@"page %d (%.0f %.0f %.0f %.0f)%@: %@", n, r.origin.x, r.origin.y, r.size.width, r.size.height, web.superview.hidden ? @" out of sight" : @"", [words stringByReplacingOccurrencesOfString:@"\n" withString:@" "]]);
  if (web.superview.hidden) return;
  // A red sheet in its place has to show: our own side is open there, and nowhere else is it covered.
  NSRect box = [web.superview convertRect:web.superview.bounds toView:nil];
  box.origin.y = gWindow.frame.size.height - NSMaxY(box);
  uint64_t before = Seen(box);
  NSView* red = [[NSView alloc] initWithFrame:web.superview.bounds];
  red.wantsLayer = YES;
  red.layer.backgroundColor = NSColor.redColor.CGColor;
  [web.superview addSubview:red];
  Wait(0.2);
  Say(Seen(box) != before, @"and it shows through our side");
  Colours([dir stringByAppendingFormat:@"/page-%d-place.png", n]);
  [red removeFromSuperview];
}

// How long after a key its letter is on the window server's picture, over 30 keys. A look takes time itself, so that is told too.
static void Timed(NSPoint p) {
  NSRect r = NSMakeRect(p.x - 200, p.y - 12, 400, 24);
  NSMutableArray<NSNumber*>* took = [NSMutableArray array];
  double looks = 0;
  int looked = 0;
  for (int i = 0; i < 30; i++) {
    Wait(0.7);  // the caret's blink starts anew with each key, and holds still for half a second
    uint64_t was = Seen(r);
    double from = Now();
    Key(@"n");
    for (;;) {
      [NSRunLoop.currentRunLoop runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.0005]];
      double look = Now();
      uint64_t now = Seen(r);
      looks += Now() - look;
      looked++;
      if (now != was || Now() - from > 1) break;
    }
    [took addObject:@((Now() - from) * 1000)];
  }
  [took sortUsingSelector:@selector(compare:)];
  Say(took.lastObject.doubleValue < 1000, [NSString stringWithFormat:@"key to screen: median %.1f ms, 95th %.1f, worst %.1f; one look %.1f ms", took[15].doubleValue, took[28].doubleValue, took[29].doubleValue, looks / looked * 1000]);
}

// The field at `p`, used with the keyboard and with an input method.
static void Typing(NSPoint p, BOOL (^snap)(NSString*)) {
  Press(p.x, p.y);
  Say(gWindow.firstResponder == gOurs, @"a press in our field gives us the keys");
  [gWindow makeFirstResponder:gPage];
  Say(gWindow.firstResponder == gOurs, @"and no one takes them while the cursor is there");
  Key(@"o");
  Type(@"éã");
  Wait(0.05);
  snap(@"typed");
  Say([Spoken() containsString:@"oéã"], @"it types o, é and ã");

  int before = gPage.presses;
  Press(700, 400);
  Say(gPage.presses == before + 1 && gWindow.firstResponder == gPage,
      [@"a press on the page takes the keys from our field: " stringByAppendingString:Holder()]);
  [gPage.typed setString:@""];
  Key(@"b");
  Say([gPage.typed isEqualToString:@"b"], [NSString stringWithFormat:@"and they arrive: '%@'", gPage.typed]);
}

// What the window server shows after a change: looked at once it has had time to land, and again for two
// seconds when our side is blank, so that a late frame is told from one that never comes.
static void Shows(NSString* png, NSString* what) {
  double from = Now();
  Wait(0.3);
  int colours = Colours(png);
  while (colours <= 20 && Now() - from < 2) { Wait(0.05); colours = Colours(png); }
  Say(colours > 20, [NSString stringWithFormat:@"%@: %d colours after %.0f ms", what, colours, (Now() - from) * 1000]);
}

// The light or dark choice, made at the hub as Settings makes it. The window hears of it from there.
static BOOL Choose(NSString* mode) {
  NSURL* url = [NSURL URLWithString:[@(getenv("INTRA_HUB_URL")) stringByAppendingString:@"/rpc"]];
  NSMutableURLRequest* ask = [NSMutableURLRequest requestWithURL:url];
  ask.HTTPMethod = @"POST";
  [ask setValue:[@"Bearer " stringByAppendingString:@(getenv("INTRA_HUB_TOKEN"))] forHTTPHeaderField:@"Authorization"];
  [ask setValue:@"application/json" forHTTPHeaderField:@"Content-Type"];
  ask.HTTPBody = [NSJSONSerialization dataWithJSONObject:@{@"jsonrpc" : @"2.0", @"id" : @1, @"method" : @"theme.set", @"params" : @{@"theme" : NSNull.null, @"mode" : mode}} options:0 error:nil];
  __block NSString* said;
  [[NSURLSession.sharedSession dataTaskWithRequest:ask completionHandler:^(NSData* d, NSURLResponse* r, NSError* e) {
    NSString* words = d ? [[NSString alloc] initWithData:d encoding:NSUTF8StringEncoding] : e.localizedDescription;
    dispatch_async(dispatch_get_main_queue(), ^{ said = words ?: @""; });
  }] resume];
  for (double from = Now(); !said && Now() - from < 5;) Wait(0.02);
  Wait(0.3);
  return said && ![said containsString:@"\"error\""];
}

// How bright the sidebar's ground is in a picture of the window, 0 to 1.
static double Ground(NSString* png) {
  NSBitmapImageRep* rep = [NSBitmapImageRep imageRepWithData:[NSData dataWithContentsOfFile:png]];
  double scale = rep.pixelsWide / gWindow.frame.size.width;
  NSUInteger px[5] = {0};
  [rep getPixel:px atX:10 * scale y:300 * scale];
  return (px[0] + px[1] + px[2]) / 765.0;
}

#include "turn.h"

// How long the main thread works in each turn of its loop (its CPU time: a window off every display waits long for the
// layer's next picture, which one on a display does not) while something moves for `seconds`: scrolling, a wheel of
// `step` points 120 times a second over the middle, or with 0 only what comes from the hub. A turn that draws is a frame.
static void Time(NSString* what, double seconds, int step) {
  NSMutableArray<NSNumber*>* turns = [NSMutableArray array];
  __block uint64_t woke = clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID);
  CFRunLoopObserverRef watch = CFRunLoopObserverCreateWithHandler(NULL, kCFRunLoopAfterWaiting | kCFRunLoopBeforeWaiting, true, 0,
      ^(CFRunLoopObserverRef o, CFRunLoopActivity at) {
        uint64_t now = clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID);
        if (at == kCFRunLoopAfterWaiting) woke = now;
        else [turns addObject:@((now - woke) / 1e6)];
      });
  CFRunLoopAddObserver(CFRunLoopGetCurrent(), watch, kCFRunLoopCommonModes);
  NSString* was = Spoken();
  __block int n = 0;
  NSTimer* wheel = !step ? nil : [NSTimer timerWithTimeInterval:1.0 / 120 repeats:YES block:^(NSTimer* t) {
    // Up for the first half, and down again.
    CGEventRef e = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitPixel, 1, ++n < seconds * 60 ? step : -step);
    CGEventSetLocation(e, CGPointMake(700, NSScreen.screens.firstObject.frame.size.height - 400));
    [gOurs scrollWheel:[NSEvent eventWithCGEvent:e]];
    CFRelease(e);
  }];
  if (wheel) [NSRunLoop.currentRunLoop addTimer:wheel forMode:NSRunLoopCommonModes];
  Wait(seconds / 2);
  Say(![was isEqualToString:Spoken()], [what stringByAppendingString:@": it moves"]);
  Wait(seconds / 2);
  [wheel invalidate];
  CFRunLoopRemoveObserver(CFRunLoopGetCurrent(), watch, kCFRunLoopCommonModes);
  CFRelease(watch);
  NSArray<NSNumber*>* busy = [[turns filteredArrayUsingPredicate:[NSPredicate predicateWithFormat:@"SELF > 0.3"]] sortedArrayUsingSelector:@selector(compare:)];
  if (!busy.count) return Say(NO, [what stringByAppendingString:@": nothing drew"]);
  double (^at)(double) = ^(double part) { return busy[(NSUInteger)(part * (busy.count - 1))].doubleValue; };
  printf("--   %s: %lu turns in %.0f s, half under %.1f ms, 95 in 100 under %.1f ms, the longest %.1f ms\n", what.UTF8String,
         (unsigned long)busy.count, seconds, at(0.5), at(0.95), at(1));
}

static void Told(NSNotificationName name, id of) { [NSNotificationCenter.defaultCenter postNotificationName:name object:of]; }

// How many pictures ours asks the Mac for in `seconds`: one for each frame it draws.
static IMP gDrawable;
static _Atomic int gFrames;
static id Drawable(id self, SEL sel) { gFrames++; return ((id (*)(id, SEL))gDrawable)(self, sel); }
static int Frames(double seconds) {
  if (!gDrawable) gDrawable = method_setImplementation(class_getInstanceMethod(CAMetalLayer.class, @selector(nextDrawable)), (IMP)Drawable);
  gFrames = 0;
  Wait(seconds);
  return gFrames;
}

// Whether what moves by itself goes on in sight and stands still behind other windows, with a chat that works on the screen.
// Only while ours is told of it does the window say it is on a display: the guard goes on asking the window itself.
static IMP gScreen;
static BOOL gBehind, gTelling;
static NSScreen* Onscreen(id self, SEL sel) { return gTelling ? NSScreen.screens.firstObject : ((NSScreen* (*)(id, SEL))gScreen)(self, sel); }
static NSWindowOcclusionState Seeing(id self, SEL sel) { return gBehind ? 0 : NSWindowOcclusionStateVisible; }
static void Covered(void) {
  gScreen = class_getMethodImplementation(object_getClass(gWindow), @selector(screen));
  class_replaceMethod(object_getClass(gWindow), @selector(screen), (IMP)Onscreen, "@@:");
  class_replaceMethod(object_getClass(gWindow), @selector(occlusionState), (IMP)Seeing, "Q@:");
  NSString* said[] = { @"behind other windows, or in the Dock, its pictures stand still", @"and go on once it shows again", @"behind them again", @"and in sight again" };
  for (int i = 0; i < 4; i++) {
    gBehind = i % 2 == 0;
    gTelling = YES;
    Told(NSWindowDidChangeOcclusionStateNotification, gWindow);
    gTelling = NO;
    Wait(0.2);  // what was on its way
    int n = Frames(1);
    Say(gBehind ? n == 0 : n > 10, [NSString stringWithFormat:@"%@: %d frames in a second", said[i], n]);
  }
}

#include "owner.h"

// Pictures over any hub, for a person to look at: once `words` are there, dark and light, then with the row
// called `words` pressed. Then `presses` one after the other, each a row or a button by its name (`right:<name>` for the right button, `cmd:<name>` with Command held, `at:<x>,<y>` for a
// place, as what shows only under the pointer; `type:<words>` for the keyboard, `time` for how fast a letter shows,
// `pages` for what the pages in a chat hold, `time:scroll` and `time:stream` for how long the frames of a chat take, `rest` for whether a still window draws nothing, `covered` for whether a ring stands still behind other windows), with a
// picture of both modes after each.
static void Look(NSString* words, NSString* dir, NSArray<NSString*>* presses) {
  for (double from = Now(); ![Spoken() containsString:words] && Now() - from < 15;) Wait(0.05);
  Say([Spoken() containsString:words], [@"the hub's rows are there: " stringByAppendingString:words]);
  for (NSString* mode in @[ @"dark", @"light" ]) {
    Say(Choose(mode), [@"the hub takes the choice: " stringByAppendingString:mode]);
    Colours([dir stringByAppendingFormat:@"/look-%@.png", mode]);
  }
  NSPoint p;
  if (Middle(words, &p)) Press(p.x, p.y);
  Wait(0.5);
  Colours([dir stringByAppendingString:@"/look-light-pressed.png"]);
  Say(Choose(@"dark"), @"and dark again");
  Colours([dir stringByAppendingString:@"/look-dark-pressed.png"]);
  int n = 0;
  for (NSString* press in presses) {
    n++;
    if ([press isEqualToString:@"pages"]) {
      Pages(gWindow.contentView.superview, dir);
      continue;
    }
    if ([press isEqualToString:@"rest"]) {
      int frames = Frames(5);
      Say(frames == 0, [NSString stringWithFormat:@"at rest it draws nothing: %d frames in 5 s", frames]);
      continue;
    }
    if ([press isEqualToString:@"covered"]) {
      Covered();
      continue;
    }
    if ([press hasPrefix:@"time:"]) {
      BOOL scrolls = [press isEqualToString:@"time:scroll"];
      Time([press substringFromIndex:5], 6, scrolls ? 60 : 0);
      Colours([dir stringByAppendingFormat:@"/press-%d-dark.png", n]);
      continue;
    }
    if ([press hasPrefix:@"type:"] || [press isEqualToString:@"time"]) {
      if ([press isEqualToString:@"time"]) Timed(p); else Type([press substringFromIndex:5]);
      Wait(0.8);
      for (NSString* mode in @[ @"light", @"dark" ]) {
        Choose(mode);
        Colours([dir stringByAppendingFormat:@"/press-%d-%@.png", n, mode]);
      }
      continue;
    }
    BOOL right = [press hasPrefix:@"right:"];
    BOOL held = [press hasPrefix:@"cmd:"];
    NSString* what = right ? [press substringFromIndex:6] : held ? [press substringFromIndex:4] : press;
    BOOL there = sscanf(press.UTF8String, "at:%lf,%lf", &p.x, &p.y) == 2;
    if (there) { Hover(p.x, p.y); Wait(0.3); }
    for (double from = Now(); !there && Now() - from < 3;) if (!(there = Middle(what, &p))) Wait(0.05);
    Say(there, [@"there to press: " stringByAppendingString:what]);
    if (!there) { fprintf(stderr, "what it can read:\n%s", Spoken().UTF8String); continue; }
    if (right) { Mouse(NSEventTypeRightMouseDown, p.x, p.y, 1); Mouse(NSEventTypeRightMouseUp, p.x, p.y, 1); }
    else {
      gHeld = held ? NSEventModifierFlagCommand : 0;
      Tap(p.x, p.y);
      gHeld = 0;
    }
    Wait(0.8);
    for (NSString* mode in @[ @"light", @"dark" ]) {
      Choose(mode);
      Colours([dir stringByAppendingFormat:@"/press-%d-%@.png", n, mode]);
    }
  }
}

// The claim a password field makes on the Mac's keys (mac/seal.m). It would take the keys of whoever is at this Mac, so
// ours is put in its place before any window of ours is made, and only then is the window said to be in front.
static int gClaims;       // held now
static BOOL gFront;       // what the window and the app say of themselves
static BOOL Seal(id v, SEL sel, BOOL on) { gClaims += on ? 1 : -1; return on; }
static BOOL Front(id self, SEL sel) { return gFront; }
static void HoldSeal(void) {
  Method m = class_getInstanceMethod(NSClassFromString(@"IntraView"), sel_registerName("seal:"));
  if (!m) fprintf(stderr, "FAIL the library has no seal: to hold\n"), _exit(70);
  method_setImplementation(m, (IMP)Seal);
}

static void Sealed(NSView* host) {
  NSPoint p;
  Chord(@"2", NSEventModifierFlagControl);
  if (Reach(@"Sort the bird calls", &p)) Press(p.x, p.y);
  for (double from = Now(); !Middle(@"Harbour key", &p) && Now() - from < 3;) Wait(0.05);
  class_replaceMethod(object_getClass(gWindow), @selector(isKeyWindow), (IMP)Front, "B@:");
  class_replaceMethod(object_getClass(NSApp), @selector(isActive), (IMP)Front, "B@:");
  gFront = YES;
  Press(p.x, p.y);
  Type(@"tide");
  Say(gWindow.firstResponder == gOurs && gClaims == 0, @"a window on no display claims no keys, even with a password field");
  // Told to our view alone: the guard goes on asking the window itself.
  class_replaceMethod(object_getClass(host), sel_registerName("onDisplay"), (IMP)Front, "B@:");
  Told(NSWindowDidBecomeKeyNotification, gWindow);
  Say(gClaims == 1, [NSString stringWithFormat:@"on one, a password field claims the keys: %d", gClaims]);
  Type(@"s");
  Say(gClaims == 1, @"once, however much is typed");
  NSPoint eye;
  for (int i = 0; i < 12 && Middle(@"Dismiss", &eye); i++) Press(eye.x, eye.y), Wait(0.3);  // what the stand-in hub refused is told over it
  Press(p.x, p.y);
  Say(Middle(@"Show Harbour key", &eye), @"it has an eye");
  Press(eye.x, eye.y);
  for (double from = Now(); !Middle(@"Hide Harbour key", &eye) && Now() - from < 3;) Wait(0.05);
  Say(Middle(@"Hide Harbour key", &eye), @"which shows the words");
  Press(p.x, p.y);
  Say(gClaims == 1, @"and it claims them while its words show");
  gFront = NO;
  Told(NSApplicationDidResignActiveNotification, NSApp);
  Say(gClaims == 0, @"another app in front gets its keys back at once");
  gFront = YES;
  Told(NSApplicationDidBecomeActiveNotification, NSApp);
  host.hidden = YES;
  Say(gClaims == 0, @"a page in full screen has them");
  host.hidden = NO;
  Chord(@"1", NSEventModifierFlagControl);
  Say(gClaims == 0, @"and so has the page, once the field is gone");
  gFront = NO;
}

int main(int argc, char** argv) {
  @autoreleasepool {
    alarm(120);  // a hang is a failure, not a wait
    setvbuf(stdout, NULL, _IOLBF, 0);
    if (argc < 3) return fprintf(stderr, "usage: window <library> <folder> [words to wait for: only pictures [what to press]...]\n"), 2;
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
    void* lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
    if (!lib) return fprintf(stderr, "%s\n", dlerror()), 1;
    void* (*create)(void*, const char*) = dlsym(lib, "gpui_shell_create");
    void (*listen)(void*, void (*)(void*, const char*), void*) = dlsym(lib, "gpui_shell_set_event_callback");
    int (*picture)(void*, int, const char*) = dlsym(lib, "gpui_shell_snapshot");
    void (*destroy)(void*) = dlsym(lib, "gpui_shell_destroy");
    int (*set_hub)(void*, const char*, const char*, const char*) = dlsym(lib, "gpui_shell_set_hub");
    if (!create || !listen || !picture || !destroy || !set_hub) return fprintf(stderr, "the library lacks Chromium's names\n"), 1;

    HoldFront();
    StayBehind();
    HoldWindows();
    HoldPictures();
    HoldSeal();
    HoldBoard();
    gWindow = MakeBrowser();
    Called(gWindow, @"1");
    gPage = [[Page alloc] initWithFrame:NSZeroRect];
    [gWindow.contentView addSubview:gPage];
    StayOff(gWindow);
    [gWindow orderBack:nil];
    EndIfShown(gWindow);

    __block int shot = 0;
    NSString* dir = @(argv[2]);
    void* shell = create((__bridge void*)gWindow.contentView, "{}");
    Say(shell != NULL, @"it opens in a view it is given");
    if (!shell) return 1;
    Say(set_hub(shell, "http://example.com:80", "t", NULL) != 0, @"it takes no hub outside this Mac");
    const char* hub = getenv("INTRA_HUB_URL");
    Say(hub && set_hub(shell, hub, getenv("INTRA_HUB_TOKEN"), NULL) == 0, @"and takes the one it is given");
    BOOL (^snap)(NSString*) = ^BOOL(NSString* name) {
      Wait(0.1);
      return picture(shell, 0, [dir stringByAppendingFormat:@"/%02d-%@.png", ++shot, name].UTF8String) == 0;
    };
    listen(shell, OnTell, NULL);
    gOurs = Ours(gWindow.contentView.superview);
    // The app's menu, with what a chord would do that the window let by.
    MakeMenu();
    // A window on no display has no display link: this stands in for it, as the driver does in the real app.
    NSView* shown = gOurs.superview;
    NSTimer* link = [NSTimer timerWithTimeInterval:1.0 / 120 repeats:YES block:^(NSTimer* t) { [shown tick:nil]; }];
    [NSRunLoop.currentRunLoop addTimer:link forMode:NSRunLoopCommonModes];
    if (argc > 3 && !strcmp(argv[3], "keys")) return Owners(), Second(create, listen, set_hub, destroy), destroy(shell), printf("%d failed\n", gFailed), gFailed ? 1 : 0;
    if (argc > 3 && !strcmp(argv[3], "turns")) return TurnsAll(dir), destroy(shell), printf("%d failed\n", gFailed), gFailed ? 1 : 0;
    if (argc > 3) {
      NSMutableArray* presses = [NSMutableArray array];
      for (int i = 4; i < argc; i++) [presses addObject:@(argv[i])];
      return Look(@(argv[3]), dir, presses), destroy(shell), gFailed ? 1 : 0;
    }
    for (double from = Now(); ![Spoken() containsString:@"Hacker News"] && Now() - from < 5;) Wait(0.02);
    Say(snap(@"open"), @"it draws");
    int colours = Colours([dir stringByAppendingString:@"/shown-open.png"]);
    Say(colours > 20, [NSString stringWithFormat:@"and the window shows it: %d colours", colours]);
    Say(gHole.origin.x == 276 && gHole.size.width == 918 && gHole.size.height == 750, [@"it says where the page goes: " stringByAppendingString:NSStringFromRect(gHole)]);
    Say([Spoken() containsString:@"Hacker News"], @"VoiceOver reads the rows the hub gave");
    double night = Ground([dir stringByAppendingString:@"/shown-open.png"]);
    BOOL took = Choose(@"light");
    Colours([dir stringByAppendingString:@"/shown-light.png"]);
    double day = Ground([dir stringByAppendingString:@"/shown-light.png"]);
    Say(took && night < 0.3 && day > 0.7, [NSString stringWithFormat:@"it follows the choice of light: %.2f, then %.2f", night, day]);
    Choose(@"dark");

    [gWindow makeFirstResponder:gOurs];
    Wait(0.05);
    Say(gWindow.firstResponder == gPage, [@"with no field focused the page has the keys: " stringByAppendingString:Holder()]);
    Say(Under(700, 400) == gPage, [@"a point on the page is the page's: " stringByAppendingString:Name(Under(700, 400))]);
    Press(700, 400);
    Say(gPage.presses == 1, [NSString stringWithFormat:@"the page takes its press: %d", gPage.presses]);
    Key(@"a");
    Say([gPage.typed isEqualToString:@"a"], [NSString stringWithFormat:@"and its key: '%@', with %@", gPage.typed, Holder()]);

    NSPoint p;
    CGEventRef wheel;
    Say(Middle(@"Design refs", &p) && [Spoken() containsString:@"Aside"], @"a folder has a place");
    Press(p.x, p.y);
    Wait(0.4);
    snap(@"folded");
    Say(![Spoken() containsString:@"Aside"], @"and a press folds it");
    Say(gPage.presses == 1, @"a press on ours never reaches the page");
    [gPage.typed setString:@""];
    Key(@"d");
    Say([gPage.typed isEqualToString:@"d"], [NSString stringWithFormat:@"and leaves the page its keys: '%@'", gPage.typed]);

    Say(!Chord(@"u", NSEventModifierFlagCommand), @"a chord nobody has is not the window's");

    if (Middle(@"Design refs", &p)) { Mouse(NSEventTypeRightMouseDown, p.x, p.y, 1); Mouse(NSEventTypeRightMouseUp, p.x, p.y, 1); Wait(0.4); }
    if (Middle(@"Rename", &p)) Press(p.x, p.y);
    Wait(0.4);
    BOOL names = Middle(gField, &p);
    Say(names, @"a folder is named in a field beside the page");
    if (names) Typing(p, snap);
    for (double from = Now(); !Middle(@"Design refs", &p) && Now() - from < 3;) Wait(0.05);
    Say(Middle(@"Design refs", &p) && ![Spoken() containsString:@"oéã"], @"and has its name again when the hub refuses the new one");

    if (Middle(@"Design refs", &p)) Mouse(NSEventTypeLeftMouseDown, p.x, p.y, 1);
    [gPage.typed setString:@""];
    while (NSEvent.pressedMouseButtons & 1) Wait(0.05);  // the display's real mouse, which someone may be using
    Key(@"c");
    Say([gPage.typed isEqualToString:@"c"], [NSString stringWithFormat:@"a press whose release never came does not keep the keys: '%@'", gPage.typed]);
    Mouse(NSEventTypeLeftMouseUp, p.x, p.y, 1);

    wheel = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitPixel, 1, -300);
    // The event belongs to no window, so its screen point is read as a point of ours: (100, 400), over the rows.
    CGEventSetLocation(wheel, CGPointMake(100, NSScreen.screens.firstObject.frame.size.height - 400));
    NSString* rows = Spoken();
    [gOurs scrollWheel:[NSEvent eventWithCGEvent:wheel]];
    CFRelease(wheel);
    Wait(0.2);
    snap(@"wheel");
    Say(![rows isEqualToString:Spoken()], @"the wheel moves the rows under it");

    NSPasteboard* board = [NSPasteboard pasteboardWithUniqueName];
    [board writeObjects:@[ [NSURL fileURLWithPath:@"/tmp/a photo.png"] ]];
    Drop* drop = [Drop new];
    drop.draggingPasteboard = board;
    drop.draggingLocation = At(700, 400);
    NSView<NSDraggingDestination>* host = (id)gOurs.superview;
    Say([host draggingUpdated:drop] == NSDragOperationNone, @"over the page a dropped file is the page's");
    [board releaseGlobally];

    Say(Under(150, 40) == host, [@"a bare press on the title strip moves the window: " stringByAppendingString:Name(Under(150, 40))]);

    Say(Under(700, 40) == host, [@"and so does the one over the page: " stringByAppendingString:Name(Under(700, 40))]);

    int moves = gMoves;
    [gWindow setContentSize:NSMakeSize(1000, 600)];
    Wait(0.1);
    Say(gMoves > moves && gHole.size.width == 718 && gHole.size.height == 550, @"the page follows a resize");
    snap(@"resized");

    wheel = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 1, -600);  // to the last row, past which it has to clamp
    CGEventSetLocation(wheel, CGPointMake(100, NSScreen.screens.firstObject.frame.size.height - 400));
    [gOurs scrollWheel:[NSEvent eventWithCGEvent:wheel]];
    CFRelease(wheel);
    Wait(0.2);
    [gWindow setContentSize:NSMakeSize(1728, 1117)];
    Wait(0.3);
    colours = Colours([dir stringByAppendingString:@"/shown-large.png"]);
    Say(colours > 20, [NSString stringWithFormat:@"it still shows in a window as large as the display: %d colours", colours]);

    // A window going in and out of full screen lays out several times before the screen shows any of it.
    for (int out = 0; out < 2; out++) {
      [CATransaction begin];
      for (int i = 0; i < 6; i++) [gWindow setContentSize:out ? NSMakeSize(1440 - i, 900) : NSMakeSize(1728, 1117 - i)];
      [CATransaction commit];
      Shows([dir stringByAppendingFormat:@"/shown-many-%d.png", out], @"after many sizes at once it still shows");
    }

    // Hidden while a page fills the screen, and back at the old size. Several times: a frame lost between
    // the resize and the screen update it waits for is lost about every other time.
    for (int i = 0; i < 6; i++) {
      host.hidden = YES;
      [gWindow setFrame:NSMakeRect(-20000, -20000, 1728, 1117) display:YES];
      Wait(0.1);
      [gWindow setFrame:NSMakeRect(-20000, -20000, 1440, 900) display:YES];
      host.hidden = NO;
      Shows([dir stringByAppendingString:@"/shown-unhidden.png"], @"back from a page's full screen it shows");
      [gWindow setFrame:NSMakeRect(-20000, -20000, 1300, 800) display:YES];
      Wait(0.1);
    }
    // Chromium lays its window out again: its own content above ours.
    [gWindow.contentView.superview addSubview:gWindow.contentView positioned:NSWindowAbove relativeTo:nil];
    [gWindow setFrame:NSMakeRect(-20000, -20000, 1728, 1117) display:YES];
    Shows([dir stringByAppendingString:@"/shown-reordered.png"], @"and after Chromium moved its views");
    Say(NSEqualSizes(gOurs.frame.size, gWindow.contentView.frame.size),
        [@"and fills the window: " stringByAppendingString:NSStringFromSize(gOurs.frame.size)]);
    Say(Under(100, 300) == gOurs, [@"and a point over the rows is still ours: " stringByAppendingString:Name(Under(100, 300))]);

    // Files dropped on the message box, from a clipboard of the drive's own.
    Chord(@"2", NSEventModifierFlagControl);
    if (Reach(@"Fold the paper", &p)) Press(p.x, p.y);
    Wait(0.3);
    NSString* file = [dir stringByAppendingString:@"/tide notes.txt"];
    [@"High water at six." writeToFile:file atomically:YES encoding:NSUTF8StringEncoding error:nil];
    board = [NSPasteboard pasteboardWithUniqueName];
    [board writeObjects:@[ [NSURL fileURLWithPath:file] ]];
    drop.draggingPasteboard = board;
    drop.draggingLocation = At(900, 600);
    Say([host draggingEntered:drop] == NSDragOperationCopy && [Spoken() containsString:@"Drop to attach"], @"files held over a chat are taken, and it says so");
    snap(@"carried");
    [host draggingExited:drop];
    Say(![Spoken() containsString:@"Drop to attach"], @"and no longer once they left");
    [host draggingEntered:drop];
    Say([host performDragOperation:drop], @"let go, they are ours");
    for (double from = Now(); ![Spoken() containsString:@"18 B"] && Now() - from < 3;) Wait(0.05);
    snap(@"dropped");
    Say([Spoken() containsString:@"Remove tide notes.txt"] && [Spoken() containsString:@"18 B"], @"and the message holds the file");
    [board releaseGlobally];
    Chord(@"1", NSEventModifierFlagControl);

    host.hidden = YES;
    Say([gWindow.contentView.superview hitTest:At(100, 200)] != gOurs && gWindow.firstResponder == gPage,
        @"hidden for a page in full screen, it takes nothing");
    host.hidden = NO;

    Owners();
    Second(create, listen, set_hub, destroy);
    Sealed(host);
    destroy(shell);
    Wait(0.1);
    Say(Ours(gWindow.contentView.superview) == nil, @"it closes and leaves nothing behind");
    printf("%d failed\n", gFailed);
  }
  return gFailed ? 1 : 0;
}
