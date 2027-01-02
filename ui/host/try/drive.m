// drive.dylib: drives the assembled Intra app like a person, from inside its own process.
// scripts/qa_app.py loads it with DYLD_INSERT_LIBRARIES into a throwaway test launch only.
// Every input is an NSEvent handed to [NSApp sendEvent:] in this process (never CGEventPost or
// any OS-level input); the app never comes to the front (front.h): "key" is answered in-process only.
//
// Protocol: client.zsh `d` connects to the Unix socket $DRIVE_DIR/d.sock, writes one line
// "<id> <cmd> <args>" and blocks reading the answer "ok <result>" / "err <why>", which comes back
// the moment the main queue runs the command (no poll on either side; every command and answer is
// also logged to $DRIVE_DIR/sock.in and $DRIVE_DIR/out). Fallback when the socket cannot be bound
// (a path over sun_path's 104 bytes): lines appended to $DRIVE_DIR/in, read every 30 ms, answered
// "<id> ok|err ..." in $DRIVE_DIR/out. Some commands answer later, when their condition holds
// (wait, hclick, settle, frames-wait): the app checks it every few ms, so a flow waits in one
// round trip instead of a shell loop of them.
// The host's own lookups (rs_find, rs_rect, rs_state, rs_hit) are exported by the Rune shell,
// Contents/Frameworks/librune_window.dylib, resolved with dlsym once Chromium has loaded it.

#include "../../../ui/host/try/away.h"
#include "../../../ui/host/try/drop.h"
#include "../../../ui/host/try/front.h"
#include "../../../ui/host/try/panel.h"
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <AudioToolbox/AudioToolbox.h>
#import <AVFoundation/AVFoundation.h>
#import <QuartzCore/QuartzCore.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>
#import <objc/runtime.h>
#import <objc/message.h>
#include <dlfcn.h>
#include <mach-o/dyld.h>
#include <string.h>
#include <crt_externs.h>
#include <zlib.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <fcntl.h>
#include <errno.h>
#include <unistd.h>
#include "../../stories/mac/keyboard.h"

typedef unsigned (*FindFn)(void*, const char*, float*, float*);
typedef unsigned (*RectFn)(void*, const char*, float*);
typedef unsigned long (*StateFn)(void*, char*, unsigned long);
typedef unsigned (*HitFn)(void*, float, float);
typedef CGImageRef (*CaptureFn)(CGRect, uint32_t, uint32_t, uint32_t);
typedef unsigned long (*SeeFn)(void*, char*, unsigned long);

static FindFn gFind;
static RectFn gRect;
static SeeFn gSee;
static StateFn gState;
static HitFn gHit;
static double (*gStep)(void*, float*, size_t);
static CaptureFn gCapture;
static NSString* gDir;
static unsigned long long gInOffset;
static BOOL gBusy;
static NSWindow* gKeyWin;
static NSPoint gPointer = {-1, -1};

static void Out(NSString* line) {
  NSString* path = [gDir stringByAppendingPathComponent:@"out"];
  FILE* f = fopen(path.fileSystemRepresentation, "a");
  if (!f) return;
  fprintf(f, "%s\n", [[line stringByReplacingOccurrencesOfString:@"\n" withString:@" "] UTF8String]);
  fclose(f);
}

// ---- the host's lookups --------------------------------------------------------------------------

// The shell library Chromium loaded (RTLD_LOCAL, so it is reopened by its own path).
static BOOL ResolveSyms(void) {
  static BOOL missing;  // the shell is loaded but lacks them: say so once, never retry
  if (missing) return NO;
  for (uint32_t i = 0; i < _dyld_image_count(); i++) {
    const char* n = _dyld_get_image_name(i);
    size_t l = n ? strlen(n) : 0, k = strlen("/librune_window.dylib");
    if (!(l > k && strcmp(n + l - k, "/librune_window.dylib") == 0)) continue;
    void* lib = dlopen(n, RTLD_NOLOAD | RTLD_LAZY | RTLD_LOCAL);
    if (!lib) return NO;
    gFind = (FindFn)dlsym(lib, "rs_find");
    gRect = (RectFn)dlsym(lib, "rs_rect");
    gState = (StateFn)dlsym(lib, "rs_state");
    gHit = (HitFn)dlsym(lib, "rs_hit");
    gSee = (SeeFn)dlsym(lib, "rs_see");
    gStep = (double (*)(void*, float*, size_t))dlsym(lib, "shell_step");
    if (!(gFind && gRect && gState && gHit)) {
      missing = YES;
      fprintf(stderr, "drive: rs_find/rs_hit/rs_rect/rs_state not all exported by librune_window.dylib\n");
      gFind = NULL;
      return NO;
    }
    return YES;
  }
  return NO;
}

static NSView* FindRune(NSView* root) {
  Class c = objc_getClass("RuneSpikeView") ?: objc_getClass("IntraView");  // IntraView: ui/host's
  if (!c || !root) return nil;
  if ([root isKindOfClass:c]) return root;
  for (NSView* s in root.subviews) {
    NSView* r = FindRune(s);
    if (r) return r;
  }
  return nil;
}

// Cached: the waits below look it up every few ms, and the window's view tree is deep.
static __weak NSView* gRuneView;
static __weak NSWindow* gPicked;  // by `other-window`: this one is driven while it is open
static NSView* Rune(void) {
  if (gPicked.isVisible) return FindRune(gPicked.contentView.superview ?: gPicked.contentView);
  // The shown window's: a profile or private switch swaps another window (its own view) into
  // the frame, and the one it covers may stay ordered in behind it, so the frontmost visible
  // window with a Rune view is the shown one. A hidden window's view is the last resort.
  NSView* c = gRuneView;
  for (NSWindow* w in NSApp.orderedWindows) {
    // Not one held see-through until it has drawn: a person sees the window under it.
    if (!w.isVisible || w.alphaValue == 0) continue;
    if (c && c.window == w) return c;
    NSView* r = FindRune(w.contentView.superview ?: w.contentView);
    if (r) { gRuneView = r; return r; }
  }
  if (c && c.window) return c;
  for (NSWindow* w in NSApp.windows) {
    NSView* r = FindRune(w.contentView.superview ?: w.contentView);
    if (r) { gRuneView = r; return r; }
  }
  return nil;
}

static void* HostOf(NSView* v) { return v ? ((void* (*)(id, SEL))objc_msgSend)(v, sel_registerName("host")) : NULL; }

// ---- "key" in this process only: the window never activates or takes focus ---------------------

static IMP gIsKey, gAppKey, gAppMain, gIsMain;
static BOOL DIsKey(id self, SEL sel) { return self == gKeyWin ? YES : ((BOOL (*)(id, SEL))gIsKey)(self, sel); }
static BOOL DIsMain(id self, SEL sel) { return self == gKeyWin ? YES : ((BOOL (*)(id, SEL))gIsMain)(self, sel); }
static id DAppKey(id self, SEL sel) { return gKeyWin ?: ((id (*)(id, SEL))gAppKey)(self, sel); }
static id DAppMain(id self, SEL sel) { return gKeyWin ?: ((id (*)(id, SEL))gAppMain)(self, sel); }
// The run's own pasteboard: a driven copy or paste never reads or writes the person's.
static NSPasteboard* gBoard;
// The file in the hand, the view that was told of it, and whether that takes it.
static Drop* gFile;
static NSView<NSDraggingDestination>* gOver;
static NSDragOperation gTakes;
static id gSource;  // the view of ours the file was dragged out of
static void InProcessKey(NSWindow* w) {
  if (gKeyWin == w) return;
  NSWindow* was = gKeyWin;
  gKeyWin = w;
  if (!gIsKey) {  // swizzled once: a later call only moves which window is "key"
    gIsKey = method_setImplementation(class_getInstanceMethod(NSWindow.class, @selector(isKeyWindow)), (IMP)DIsKey);
    gIsMain = method_setImplementation(class_getInstanceMethod(NSWindow.class, @selector(isMainWindow)), (IMP)DIsMain);
    gAppKey = method_setImplementation(class_getInstanceMethod(NSApplication.class, @selector(keyWindow)), (IMP)DAppKey);
    gAppMain = method_setImplementation(class_getInstanceMethod(NSApplication.class, @selector(mainWindow)), (IMP)DAppMain);
  }
  // The key window is the main one too, and Chromium counts the window that was in front last by either.
  for (NSNotificationName n in was ? @[ NSWindowDidResignKeyNotification, NSWindowDidResignMainNotification ] : @[])
    [[NSNotificationCenter defaultCenter] postNotificationName:n object:was];
  for (NSNotificationName n in w ? @[ NSWindowDidBecomeMainNotification, NSWindowDidBecomeKeyNotification ] : @[])
    [[NSNotificationCenter defaultCenter] postNotificationName:n object:w];
}

// ---- off every display ---------------------------------------------------------------------------
// An alpha-0 window captures as empty pixels, so the drive moves the window wholly outside every
// display first and only then makes it opaque; if it is ever moved back onto a display, it goes
// to alpha 0 at once (ui/host/try/away.h; window-invisible.py checks the same from outside).

// Host frames the driver's 60 Hz tick has run (the waits count frames, not wall time).
static unsigned long gTicks;
static BOOL gTicking;
static unsigned long Ticks(void) { return gTicking ? gTicks : (unsigned long)(CACurrentMediaTime() * 60); }

// (s101cover finding, reverted: answering fully-visible/-screen here changed nothing — the
// paint gate was the GPU process presenting only on a real display; ours launches
// the test app with --disable-gpu so software compositing presents offscreen instead.)

// macOS full screen takes over the person's display and Space. Here the window takes a display's
// size where it stands, and its delegate hears the same four calls, as far apart.
static const double kFullScreenSecs = 0.7;  // as long as macOS animates it
static void DToggleFullScreen(NSWindow* w, SEL sel, id sender) {
  static char kBefore;
  NSValue* before = objc_getAssociatedObject(w, &kBefore);
  NSRect to = before ? before.rectValue : (NSRect){w.frame.origin, NSScreen.mainScreen.frame.size};
  objc_setAssociatedObject(w, &kBefore, before ? nil : [NSValue valueWithRect:w.frame], OBJC_ASSOCIATION_RETAIN);
  NSNotificationCenter* tell = NSNotificationCenter.defaultCenter;
  [tell postNotificationName:before ? NSWindowWillExitFullScreenNotification : NSWindowWillEnterFullScreenNotification object:w];
  dispatch_time_t (^after)(double) = ^(double s) { return dispatch_time(DISPATCH_TIME_NOW, (int64_t)(s * NSEC_PER_SEC)); };
  dispatch_after(after(kFullScreenSecs / 2), dispatch_get_main_queue(), ^{ [w setFrame:to display:YES]; });
  dispatch_after(after(kFullScreenSecs), dispatch_get_main_queue(), ^{
    [tell postNotificationName:before ? NSWindowDidExitFullScreenNotification : NSWindowDidEnterFullScreenNotification object:w];
  });
}

// AppKit and Chromium (its page dialogs) fade a window by telling the window server themselves, past
// setAlphaValue. These are the calls they have; where the server does not have the window away the answer is always 0.
extern int CGSSetWindowAlpha(int cid, uint32_t wid, float alpha);
extern int CGSSetWindowListAlpha(int cid, const uint32_t* wids, int n, float alpha, float secs);
extern int SLSTransactionSetWindowAlpha(CFTypeRef transaction, uint32_t wid, float alpha);
static float ShownAlpha(uint32_t wid, float alpha) {
  return !gDir || (alpha > 0 && Unseen(wid)) ? alpha : 0;
}
static int DListAlpha(int cid, const uint32_t* wids, int n, float alpha, float secs) {
  int err = 0;
  for (int i = 0; i < n; i++) err |= CGSSetWindowListAlpha(cid, wids + i, 1, ShownAlpha(wids[i], alpha), secs);
  return err;
}
static int DAlpha(int cid, uint32_t wid, float alpha) { return CGSSetWindowAlpha(cid, wid, ShownAlpha(wid, alpha)); }
static int DTransactionAlpha(CFTypeRef t, uint32_t wid, float alpha) {
  return SLSTransactionSetWindowAlpha(t, wid, ShownAlpha(wid, alpha));
}

// A page's own drag (a link, an image, selected text) becomes a system drag: it belongs to the
// person's real pointer and draws its picture on their display, in a window none of the calls above
// hears of. Here it is refused before it starts, noted for `pagedrag`, and the page is told it ended.
static NSString* gPageDrag;
static CGImageRef gHeldFile;  // the picture of the file in the hand, as the screens gave it: the Mac draws it over every window, so no picture has it
static void HoldPicture(NSImage* of) {
  CGImageRef was = gHeldFile;
  NSRect at = NSMakeRect(0, 0, 64, 64);
  gHeldFile = of ? CGImageRetain([of CGImageForProposedRect:&at context:nil hints:nil]) : NULL;
  // A film's own thread may be drawing the last one.
  if (was) dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), dispatch_get_main_queue(), ^{ CGImageRelease(was); });
}
// A file dragged out of our own screens stays in the drive's hand: `carry X Y` holds it over a point, `let-go` drops it there.
static id DBeginDrag(NSView* v, SEL sel, NSArray<NSDraggingItem*>* items, NSEvent* e, id source) {
  if (source == v && [v isKindOfClass:NSClassFromString(@"IntraView")]) {
    gFile = [Drop new], gFile.draggingPasteboard = [NSPasteboard pasteboardWithUniqueName];
    [gFile.draggingPasteboard clearContents];
    [gFile.draggingPasteboard writeObjects:@[ items[0].item ]];
    id picture = items[0].imageComponents.firstObject.contents;
    HoldPicture([picture isKindOfClass:NSImage.class] ? picture : nil);
    gSource = source;
    return nil;
  }
  gPageDrag = [NSString stringWithFormat:@"%@ items=%lu", NSStringFromClass(v.class), (unsigned long)items.count];
  NSPoint at = [v.window convertPointToScreen:e.locationInWindow];
  // Both calls AppKit makes, in its order: Chromium counts on hearing the first before the second.
  dispatch_async(dispatch_get_main_queue(), ^{
    if ([source respondsToSelector:@selector(draggingSession:willBeginAtPoint:)]) [source draggingSession:(id)nil willBeginAtPoint:at];
    if ([source respondsToSelector:@selector(draggingSession:endedAtPoint:operation:)])
      [source draggingSession:(id)nil endedAtPoint:at operation:NSDragOperationNone];
  });
  return nil;
}
static void HoldEveryWindow(void) {
  method_setImplementation(class_getInstanceMethod(NSView.class, @selector(beginDraggingSessionWithItems:event:source:)), (IMP)DBeginDrag);
  HoldWindows();
  HoldPanels();
  SwapWindow(@selector(toggleFullScreen:), (IMP)DToggleFullScreen);
}

// Chromium opens a new window at its own place on a display (the one shown after the private
// window's last tab closes): left there it stays at alpha 0, and every picture after it is empty.
// A shown Intra window goes back off every display; any other window on one stays at alpha 0.
static void KeepOff(NSWindow* w) {
  if (!OnAnyScreen(w.frame)) {
    if (w.alphaValue < 1) w.alphaValue = 1;
  } else if (w.isVisible && FindRune(w.contentView.superview ?: w.contentView)) {
    MoveOff(w);
  } else if (w.alphaValue > 0) {
    w.alphaValue = 0;
  }
}

static NSString* Offscreen(NSWindow* w) {
  LetGo(w);
  gOffWin = w;
  MoveOff(w);
  if (OnAnyScreen(w.frame)) return [NSString stringWithFormat:@"refused: window still on a display at %@", NSStringFromRect(w.frame)];
  static id obs;
  if (!obs)
    obs = [[NSNotificationCenter defaultCenter] addObserverForName:NSWindowDidMoveNotification object:nil queue:nil usingBlock:^(NSNotification* n) {
      KeepOff(n.object);
    }];
  // A window shown later (a swap, a popup) moved before it was visible: placed now.
  static id shown;
  if (!shown)
    shown = [[NSNotificationCenter defaultCenter] addObserverForName:NSWindowDidUpdateNotification object:nil queue:nil usingBlock:^(NSNotification* n) {
      if ([n.object isVisible]) KeepOff(n.object);
    }];
  // The host draws on its view's display link, which stops for a window on no display: the
  // driver ticks it at 120 Hz instead, as a ProMotion display's link would.
  static dispatch_source_t ticks;
  if (!ticks) {
    ticks = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
    dispatch_source_set_timer(ticks, DISPATCH_TIME_NOW, NSEC_PER_SEC / 120, NSEC_PER_MSEC / 4);
    dispatch_source_set_event_handler(ticks, ^{
      // To ask which window is in front takes the Mac half a millisecond: 6% of a core at each tick, which would be measured as the app's.
      static __weak NSView* ticked;
      static int looks;
      if (!ticked.window.visible || looks++ % 30 == 0) ticked = Rune();
      NSView* v = ticked;
      if (v && !OnAnyScreen(v.window.frame)) {
        ((void (*)(id, SEL, id))objc_msgSend)(v, sel_registerName("tick:"), nil);
        gTicks++;
      }
    });
    dispatch_resume(ticks);
    gTicking = YES;
  }
  w.alphaValue = 1;
  return [NSString stringWithFormat:@"frame=%@ alpha=%.0f", NSStringFromRect(w.frame), w.alphaValue];
}

// ---- input --------------------------------------------------------------------------------------

static NSPoint WinPt(NSView* v, double x, double y) { return [v convertPoint:NSMakePoint(x, y) toView:nil]; }

// A press, drag or release goes to the app, which hands it to its window, as a hand's does. So what
// listens to the app's events hears it (an extension's popup, #2568). AppKit then finds the view under
// it, moves first responder there before that view's mouseDown, and keeps the drag with it. Focus is
// what makes a page the shown one (Split View's other half), so a press handed straight to the view
// (as this did) is no press at all. Marked as another process's, so a window that is not the active
// one takes the press itself instead of spending it on activation.
// The button the drive holds, in place of the person's own mouse (NSEvent.pressedMouseButtons).
static NSUInteger gHeld;
static NSUInteger DPressedMouseButtons(id self, SEL _cmd) { return gHeld; }
// A page of the Mac's own web view takes a press only in the app the person is in, which a driven app never is.
static BOOL DTakesPress(id self, SEL _cmd, NSEvent* e) { return YES; }
// The press on its way is the app's current event, as one that came from the Mac is.
static NSEvent* gPosted;
static IMP gCurrentEvent;
static NSEvent* DCurrentEvent(id self, SEL _cmd) { return gPosted ?: ((id (*)(id, SEL))gCurrentEvent)(self, _cmd); }

static void Press(NSWindow* w, NSEvent* e) {
  static BOOL takes;  // WebKit comes with the app's own code, after this is loaded
  Class web = takes ? nil : NSClassFromString(@"WKWebView");
  if (web) takes = method_setImplementation(class_getInstanceMethod(web, @selector(acceptsFirstMouse:)), (IMP)DTakesPress) != NULL;
  // A press on another window than the key one makes it that first, as the window server does.
  if (e.type == NSEventTypeLeftMouseDown && gKeyWin && gKeyWin != w && w.canBecomeKeyWindow) InProcessKey(w);
  if (e.type == NSEventTypeLeftMouseDown) gHeld = 1;
  if (e.type == NSEventTypeLeftMouseUp) gHeld = 0;
  CGEventRef c = CGEventCreateCopy(e.CGEvent);
  CGEventSetIntegerValueField(c, kCGEventSourceUnixProcessID, 1);
  NSEvent* posted = [NSEvent eventWithCGEvent:c];
  CFRelease(c);
  NSEvent* before = gPosted;
  gPosted = posted.window == w ? posted : e;
  [NSApp sendEvent:gPosted];
  gPosted = before;
}

// ---- the pointer --------------------------------------------------------------------------------------
// The one a person would see, whoever set it: every -[NSCursor set] of this process ends here and never at the
// person's own pointer. AppKit asks the view under the pointer for it (setCursorForMouseLocation:) when a cursor rect
// was dropped or crossed, but at the person's pointer: here it asks at the driven one.

static NSCursor* gCursor;
static CGImageRef gCursorImage;  // as it is drawn in a picture
static NSPoint gCursorAt = {-1, -1};  // the driven pointer in the window's points, from its top left corner
static BOOL gDrawPointer;
static NSMutableArray<NSString*>* gCursorsSet;  // every change since the last `pointer`

static NSString* CursorName(NSCursor* c) {
  if (!c || c == NSCursor.arrowCursor) return @"arrow";
  NSDictionary* known = @{ @"hand" : NSCursor.pointingHandCursor, @"text" : NSCursor.IBeamCursor, @"resize left and right" : NSCursor.resizeLeftRightCursor,
                           @"resize up and down" : NSCursor.resizeUpDownCursor, @"open hand" : NSCursor.openHandCursor, @"closed hand" : NSCursor.closedHandCursor,
                           @"zoom in" : NSCursor.zoomInCursor, @"zoom out" : NSCursor.zoomOutCursor, @"not allowed" : NSCursor.operationNotAllowedCursor,
                           @"crosshair" : NSCursor.crosshairCursor, @"columns" : NSCursor.columnResizeCursor, @"rows" : NSCursor.rowResizeCursor };
  for (NSString* name in known) if (known[name] == c) return name;
  return @"another";
}

static void DSetCursor(NSCursor* self, SEL sel) {
  if (self == gCursor) return;
  gCursor = self;
  if (!gCursorsSet) gCursorsSet = [NSMutableArray array];
  [gCursorsSet addObject:CursorName(self)];
  CGImageRef was = gCursorImage;
  gCursorImage = CGImageRetain([self.image CGImageForProposedRect:NULL context:nil hints:nil]);
  // A film's own thread may be drawing the last one.
  if (was) dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), dispatch_get_main_queue(), ^{ CGImageRelease(was); });
}
static NSCursor* DSystemCursor(id self, SEL sel) { return gCursor ?: NSCursor.arrowCursor; }

static IMP gAskCursor;
static void DAskCursor(id manager, SEL sel, NSPoint at) {
  NSView* v = Rune();
  NSWindow* w = [manager respondsToSelector:@selector(window)] ? [manager window] : nil;
  if (w != v.window) return;
  if (gPointer.x >= 0) ((void (*)(id, SEL, NSPoint))gAskCursor)(manager, sel, [v convertPoint:gPointer toView:nil]);
}

static void OwnPointer(void) {
  method_setImplementation(class_getInstanceMethod(NSCursor.class, @selector(set)), (IMP)DSetCursor);
  method_setImplementation(class_getClassMethod(NSCursor.class, @selector(currentSystemCursor)), (IMP)DSystemCursor);
  Method ask = class_getInstanceMethod(NSClassFromString(@"_NSTrackingAreaAKManager"), sel_registerName("setCursorForMouseLocation:"));
  if (!ask) { fprintf(stderr, "FAIL this macOS asks for the pointer another way; a driven one cannot be read\n"); _exit(70); }
  gAskCursor = method_setImplementation(ask, (IMP)DAskCursor);
}

// The views with a cursor rect or a cursor area under the point: AppKit asks again when they are others.
static NSUInteger CursorViews(NSView* n, NSPoint at) {
  if (n.hidden || !NSPointInRect([n convertPoint:at fromView:nil], n.visibleRect)) return 0;
  NSUInteger all = 0;
  BOOL asks = ((BOOL (*)(id, SEL, id))objc_msgSend)(n.window, sel_registerName("_hasCursorRectsForView:"), n);
  for (NSTrackingArea* t in n.trackingAreas) if (t.options & NSTrackingCursorUpdate) asks = YES;
  if (asks) all = (NSUInteger)(__bridge void*)n;
  for (NSView* c in n.subviews) all = all * 31 + CursorViews(c, at);
  return all;
}

static void PointerMoved(NSView* v, NSPoint p) {
  static NSUInteger over;
  gCursorAt = NSMakePoint(p.x, v.window.frame.size.height - p.y);
  NSUInteger now = CursorViews(v.window.contentView.superview, p);
  if (now == over || gHeld) return;
  over = now;
  ((void (*)(id, SEL, NSPoint))objc_msgSend)(v.window, sel_registerName("_setCursorForMouseLocation:"), p);
}

// `img`, a picture of the window, with the pointer in it. Takes `img`.
static CGImageRef WithPointer(CGImageRef img, double minX, double minY, double sx) {
  NSCursor* c = gCursor ?: NSCursor.arrowCursor;
  if (!img || !gDrawPointer || gCursorAt.x < 0) return img;
  CGImageRef mark = gCursorImage ?: [c.image CGImageForProposedRect:NULL context:nil hints:nil];
  size_t w = CGImageGetWidth(img), h = CGImageGetHeight(img);
  CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, 0, CGImageGetColorSpace(img), (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
  if (!ctx) return img;
  CGContextDrawImage(ctx, CGRectMake(0, 0, w, h), img);
  CGImageRef held = gHeldFile;
  if (held) CGContextDrawImage(ctx, CGRectMake((gCursorAt.x - minX - 16) * sx, h - (gCursorAt.y - minY + 16) * sx, 32 * sx, 32 * sx), held);
  NSSize s = c.image.size;
  CGContextDrawImage(ctx, CGRectMake((gCursorAt.x - minX - c.hotSpot.x) * sx, h - (gCursorAt.y - minY - c.hotSpot.y + s.height) * sx, s.width * sx, s.height * sx), mark);
  CGImageRef out = CGBitmapContextCreateImage(ctx);
  CGContextRelease(ctx);
  CGImageRelease(img);
  return out;
}

static void Mouse(NSView* v, NSEventType t, double x, double y, NSEventModifierFlags mods) {
  NSPoint p = WinPt(v, x, y);
  // A Chromium bubble (a child window: the Widevine prompt, the omnibox popup) over the
  // point takes the event. Hit-test it directly, in its own window's coordinates, the
  // same way the press below reaches views under the Rune view.
  NSWindow* w = v.window;
  NSPoint sp = [w convertPointToScreen:p];
  for (NSWindow* c in [w.childWindows reverseObjectEnumerator]) {
    if (!c.isVisible || !NSMouseInRect(sp, c.frame, NO)) continue;
    NSPoint cp = [c convertPointFromScreen:sp];
    NSView* chit = [c.contentView hitTest:[c.contentView convertPoint:cp fromView:nil]];
    if (!chit) continue;
    NSEvent* ce = [NSEvent mouseEventWithType:t location:cp modifierFlags:mods timestamp:NSProcessInfo.processInfo.systemUptime
                                 windowNumber:c.windowNumber context:nil eventNumber:0 clickCount:1
                                     pressure:(t == NSEventTypeLeftMouseDown ? 1 : 0)];
    if (t == NSEventTypeLeftMouseDown || t == NSEventTypeLeftMouseDragged || t == NSEventTypeLeftMouseUp) {
      Press(c, ce);
    } else {
      [c sendEvent:ce];
    }
    gPointer = NSMakePoint(x, y);
    return;
  }
  NSEvent* e = [NSEvent mouseEventWithType:t location:p modifierFlags:mods timestamp:NSProcessInfo.processInfo.systemUptime
                              windowNumber:v.window.windowNumber context:nil eventNumber:0 clickCount:1
                                  pressure:(t == NSEventTypeLeftMouseDown ? 1 : 0)];
  NSView* hit = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:p fromView:nil]];
  if (t == NSEventTypeLeftMouseDown || t == NSEventTypeLeftMouseDragged || t == NSEventTypeLeftMouseUp) {
    Press(v.window, e);
  } else {
    [NSApp sendEvent:e];
    // A person's pointer reaches the view under it (its tracking area) and the Rune view (its
    // whole-window tracking area: the shell's hover zones and reveals), so hand the moved event
    // straight to both. [NSApp sendEvent:] alone never
    // arrives in this off-display, never-activated window (the hover flow: the Rune view is
    // first responder and rs_hit owns the point, yet no peek opens), and skipping the hit view
    // when it is the first responder starved exactly that case. The Rune view gets it even over
    // the page (hit is the page's view there), so leaving a zone still fires its hover exit.
    // A repeated moved at the same point is a no-op in both receivers.
    if (t == NSEventTypeMouseMoved) {
      if (hit && [hit respondsToSelector:@selector(mouseMoved:)]) [hit mouseMoved:e];
      NSView* ours = [v respondsToSelector:@selector(ours)] ? [v valueForKey:@"ours"] : v;  // the tracking area is its own
      if (ours && hit != ours) [ours mouseMoved:e];
    }
  }
  gPointer = NSMakePoint(x, y);
  PointerMoved(v, p);
}

// A path of moves from the last pointer spot to (x, y), as a hand moves.
static void MoveTo(NSView* v, double x, double y) {
  NSPoint a = gPointer.x < 0 ? NSMakePoint(x + 120, y + 80) : gPointer;
  NSEventType t = gHeld ? NSEventTypeLeftMouseDragged : NSEventTypeMouseMoved;
  for (int i = 1; i <= 8; i++) Mouse(v, t, a.x + (x - a.x) * i / 8.0, a.y + (y - a.y) * i / 8.0, 0);
}

// One step of a trackpad's pinch at window point `p`: `phase` 1 begins it, 2 goes on, 4 lifts. AppKit makes no such event, so it
// is made of the fields the trackpad's own has.
static NSEvent* Magnify(NSView* v, NSPoint p, double by, int64_t phase) {
  static void (*at)(CGEventRef, CGPoint);
  if (!at) at = (void (*)(CGEventRef, CGPoint))dlsym(RTLD_DEFAULT, "CGEventSetWindowLocation");
  CGEventRef c = CGEventCreate(NULL);
  if (!c || !at) return nil;
  CGEventSetType(c, (CGEventType)29);
  CGEventSetIntegerValueField(c, (CGEventField)110, 8);
  CGEventSetDoubleValueField(c, (CGEventField)113, by);
  CGEventSetIntegerValueField(c, (CGEventField)132, phase);
  CGEventSetIntegerValueField(c, (CGEventField)51, v.window.windowNumber);
  at(c, CGPointMake(p.x, v.window.frame.size.height - p.y));
  NSEvent* e = [NSEvent eventWithCGEvent:c];
  CFRelease(c);
  return e.type == NSEventTypeMagnify ? e : nil;
}

// A scroll at a point of the window. The event belongs to no window, so macOS reads its place against the main display,
// from the top: unflipped, it landed elsewhere on each display.
static NSEvent* WheelEvent(NSPoint at, double dy, NSEventModifierFlags mods, BOOL precise) {
  CGEventRef cg = CGEventCreateScrollWheelEvent(NULL, precise ? kCGScrollEventUnitPixel : kCGScrollEventUnitLine, 1, (int32_t)dy);
  CGEventSetLocation(cg, CGPointMake(at.x, NSScreen.screens.firstObject.frame.size.height - at.y));
  if (mods) CGEventSetFlags(cg, (CGEventFlags)(mods & NSEventModifierFlagDeviceIndependentFlagsMask));
  NSEvent* e = [NSEvent eventWithCGEvent:cg];
  CFRelease(cg);
  return e;
}

// One step of two fingers across the trackpad, `dx` points: negative is to the left.
// `phase` as a trackpad says it: 1 the fingers land, 2 they move, 4 they lift.
static NSEvent* SwipeEvent(NSPoint at, double dx, int64_t phase) {
  CGEventRef cg = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitPixel, 2, 0, (int32_t)dx);
  CGEventSetIntegerValueField(cg, kCGScrollWheelEventScrollPhase, phase);
  CGEventSetLocation(cg, CGPointMake(at.x, NSScreen.screens.firstObject.frame.size.height - at.y));
  NSEvent* e = [NSEvent eventWithCGEvent:cg];
  CFRelease(cg);
  return e;
}

static NSEventModifierFlags ParseMods(NSString* s) {
  NSEventModifierFlags f = 0;
  if ([s containsString:@"cmd"]) f |= NSEventModifierFlagCommand;
  if ([s containsString:@"shift"]) f |= NSEventModifierFlagShift;
  if ([s containsString:@"alt"]) f |= NSEventModifierFlagOption;
  if ([s containsString:@"ctrl"]) f |= NSEventModifierFlagControl;
  return f;
}

// macOS adds Globe-key items to the menu bar (e: the emoji picker, d: dictation, f: full screen) and
// matches them on a made-up plain key, which a real plain key never does: a page that leaves an e
// unused would open the picker on the person's display. In a driven app those items have no key.
// macOS can add them again, so every key asks.
static void DropGlobeKeys(NSMenu* menu) {
  for (NSMenuItem* it in menu.itemArray) {
    if (it.submenu) DropGlobeKeys(it.submenu);
    NSEventModifierFlags f = it.keyEquivalentModifierMask;
    if (it.keyEquivalent.length && (f & NSEventModifierFlagFunction) && !(f & (NSEventModifierFlagCommand | NSEventModifierFlagControl | NSEventModifierFlagOption)))
      it.keyEquivalent = @"";
  }
}

// A key the way the OS delivers a person's press. NSApp offers a chord, and Escape, to the key
// window's performKeyEquivalent:, then the main menu, then the window's sendEvent:. That order is
// spelled out here: this process is never active, so [NSApp sendEvent:] skips the key window,
// which sent ⌘F to Chromium's Find menu item and dropped Escape (#1684). A plain key goes to the
// window, where NSApp would take it: [NSApp sendEvent:] drops it for the same reason.
// With Shift a letter is a capital to `charactersIgnoringModifiers`: a small one there is the menu's Undo, never its Redo.
static NSString* Ignoring(NSString* chars, NSEventModifierFlags mods) { return mods & NSEventModifierFlagShift ? chars.uppercaseString : chars; }

// NSApp's order for a chord and Escape, for a window that is key.
static void HandKey(NSWindow* w, NSEvent* e) {
  BOOL chord = (e.modifierFlags & (NSEventModifierFlagCommand | NSEventModifierFlagControl)) || e.keyCode == 53;
  if (chord && e.type == NSEventTypeKeyDown && ([w performKeyEquivalent:e] || [NSApp.mainMenu performKeyEquivalent:e])) return;
  [w sendEvent:e];
}

// A key the page did not use comes back: Chromium hands it to NSApp once more, and then Escape stops the page and Command Left goes
// back. An active app offers it to its key window, as above; this one would drop it.
static IMP gAppSend;
static void DAppSend(NSApplication* self, SEL sel, NSEvent* e) {
  BOOL key = e.type == NSEventTypeKeyDown || e.type == NSEventTypeKeyUp;
  if (key && gKeyWin && e.window == gKeyWin) return HandKey(gKeyWin, e);
  ((void (*)(id, SEL, NSEvent*))gAppSend)(self, sel, e);
}

static void Key(NSView* v, NSEventModifierFlags mods, NSString* chars, unsigned short code) {
  InProcessKey(v.window);
  DropGlobeKeys(NSApp.mainMenu);
  if (!gAppSend) gAppSend = method_setImplementation(class_getInstanceMethod(NSApplication.class, @selector(sendEvent:)), (IMP)DAppSend);
  NSEventType ts[2] = {NSEventTypeKeyDown, NSEventTypeKeyUp};
  for (int k = 0; k < 2; k++) {
    NSEvent* e = [NSEvent keyEventWithType:ts[k] location:NSZeroPoint modifierFlags:mods timestamp:NSProcessInfo.processInfo.systemUptime
                              windowNumber:v.window.windowNumber context:nil characters:chars charactersIgnoringModifiers:Ignoring(chars, mods)
                                 isARepeat:NO keyCode:code];
    HandKey(v.window, e);
  }
}

// What the keyboard of this Mac has a key for, of each character: the key, and Shift or Option with it. AppKit reads the
// key code again through the same layout, so the character it types is this one; one that waits for a second key (an
// accent) has none here.
static NSDictionary<NSString*, NSNumber*>* Layout(void) {
  static NSMutableDictionary* all;
  if (all) return all;
  all = [NSMutableDictionary dictionary];
  TISInputSourceRef source = TISCopyCurrentKeyboardLayoutInputSource();
  CFDataRef data = source ? TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData) : NULL;
  if (data) {
    const UCKeyboardLayout* layout = (const UCKeyboardLayout*)CFDataGetBytePtr(data);
    const NSUInteger with[] = {0, NSEventModifierFlagShift, NSEventModifierFlagOption, NSEventModifierFlagOption | NSEventModifierFlagShift};
    for (int m = 0; m < 4; m++)
      for (unsigned short code = 0; code < 128; code++) {
        UInt32 held = ((with[m] & NSEventModifierFlagShift ? shiftKey : 0) | (with[m] & NSEventModifierFlagOption ? optionKey : 0)) >> 8, dead = 0;
        UniChar out[4];
        UniCharCount n = 0;
        if (UCKeyTranslate(layout, code, kUCKeyActionDown, held, LMGetKbdType(), 0, &dead, 4, &n, out) != noErr || dead || n != 1) continue;
        if (out[0] < 0x20 || out[0] == 0x7f || (out[0] >= 0xf700 && out[0] <= 0xf8ff)) continue;
        NSString* c = [NSString stringWithCharacters:out length:1];
        if (!all[c]) all[c] = @(with[m] | code);
      }
  }
  if (source) CFRelease(source);
  return all;
}

// Types one character as a keyboard does. Only one the keyboard has no key for (an emoji, a letter with an accent) comes
// as an input method gives it: a Space given that way once hid that no field took the key (2026-12-24).
static void TypeOne(NSView* v, NSString* c) {
  NSNumber* key = Layout()[c];
  id fr = v.window.firstResponder;
  if (key) Key(v, key.unsignedIntegerValue & NSEventModifierFlagDeviceIndependentFlagsMask, c, key.unsignedIntegerValue & 0xffff);
  else if ([fr respondsToSelector:@selector(insertText:replacementRange:)]) [fr insertText:c replacementRange:NSMakeRange(NSNotFound, 0)];
  else Key(v, 0, c, 0);
}
static void TypeAll(NSView* v, NSString* text, void (^after)(void)) {
  [text enumerateSubstringsInRange:NSMakeRange(0, text.length) options:NSStringEnumerationByComposedCharacterSequences
                        usingBlock:^(NSString* c, NSRange at, NSRange around, BOOL* stop) { TypeOne(v, c); if (after) after(); }];
}

// The menus an item stands in, from the bar down: "View/Developer".
static NSString* MenuPath(NSMenu* menu) {
  NSMenu* over = menu.supermenu;
  return !over ? @"" : over.supermenu ? [NSString stringWithFormat:@"%@/%@", MenuPath(over), menu.title] : menu.title;
}

static void MenuChords(NSMenu* menu, NSMutableArray* out, BOOL all) {
  [menu update];
  for (NSMenuItem* item in menu.itemArray) {
    if (item.hidden) continue;
    if (item.submenu) {
      NSString* what = item.submenu == NSApp.helpMenu ? @"helpMenu" : menu.supermenu ? @"submenu" : @"menu";
      if (all) [out addObject:[NSString stringWithFormat:@"|1|%@|0|%@|%@", what, menu.supermenu ? item.title : item.submenu.title, MenuPath(menu)]];
      MenuChords(item.submenu, out, all);
      continue;
    }
    if (all && item.separatorItem) [out addObject:[NSString stringWithFormat:@"|0|separator|0||%@", MenuPath(menu)]];
    if (all && !item.separatorItem && !item.keyEquivalent.length) [out addObject:[NSString stringWithFormat:@"|%d|%@|%ld|%@|%@", item.isEnabled, item.action ? NSStringFromSelector(item.action) : @"-", (long)item.tag, item.title, MenuPath(menu)]];
    if (!item.keyEquivalent.length) continue;
    NSEventModifierFlags f = item.keyEquivalentModifierMask;
    BOOL shift = (f & NSEventModifierFlagShift) || ![item.keyEquivalent isEqualToString:item.keyEquivalent.lowercaseString];
    unichar c = [item.keyEquivalent.lowercaseString characterAtIndex:0];
    NSString* key = c > 0x20 && c < 0x7f ? [NSString stringWithCharacters:&c length:1] : [NSString stringWithFormat:@"u%04x", c];
    [out addObject:[NSString stringWithFormat:@"%@%@%@%@%@|%d|%@|%ld|%@|%@", (f & NSEventModifierFlagCommand) ? @"cmd-" : @"",
                      (f & NSEventModifierFlagControl) ? @"ctrl-" : @"", (f & NSEventModifierFlagOption) ? @"alt-" : @"", shift ? @"shift-" : @"",
                      key, item.isEnabled, item.action ? NSStringFromSelector(item.action) : @"-", (long)item.tag, item.title, MenuPath(menu)]];
  }
}

// One host frame: the runtime reads a field's keys once per frame, so a burst of keys between two
// frames keeps only the last (a person never types faster than the display).
static void Frame(NSView* v) { ((void (*)(id, SEL, id))objc_msgSend)(v, sel_registerName("tick:"), nil); }

// The key of a character, by the same layout. One without a key is refused: sent as another key's code, a Cmd-comma was
// Cmd-A to the window and a comma to the browser (2026-12-24).
static const unsigned short NO_KEY = 0xffff;
static unsigned short CodeFor(NSString* c) {
  NSNumber* key = Layout()[c] ?: Layout()[c.lowercaseString];
  return key ? key.unsignedIntegerValue & 0xffff : NO_KEY;
}

// ---- pictures -----------------------------------------------------------------------------------

// kCGWindowListOptionIncludingWindow, by window id, no framing; nominal resolution (points)
// unless `retina`, which keeps the backing pixels (2x on a Retina display) for text crops.
// Chromium bubbles (the Widevine permission prompt, the omnibox popup) are child windows,
// which a by-id capture of the main window excludes. Composite visible children onto a
// canvas covering their union with the main window (a bubble anchored to the unshown
// toolbar can clamp outside the main bounds entirely — with the test window off-display
// it lands on a real display, thousands of points away). gCapMin/gCapSx tell Ocr where
// the canvas origin sits in main-window points and the pixels-per-point, so hit
// coordinates stay in the caller's window points.
static double gCapMinX = 0, gCapMinY = 0, gCapSx = 1;
static CGImageRef CaptureAt(NSWindow* w, BOOL retina) {
  if (!gCapture) return NULL;
  CGImageRef main = gCapture(CGRectNull, 1 << 3, (uint32_t)w.windowNumber, (1 << 0) | (retina ? 0 : (1 << 4)));
  if (!main) return NULL;
  double sx = (double)CGImageGetWidth(main) / w.contentView.frame.size.width;
  gCapMinX = 0; gCapMinY = 0; gCapSx = sx;
  NSMutableArray<NSWindow*>* kids = [NSMutableArray array];
  for (NSWindow* c in w.childWindows) {
    if (c.isVisible && !NSIsEmptyRect(c.frame)) [kids addObject:c];
  }
  if (!kids.count) return main;
  double W = w.contentView.frame.size.width, H = w.contentView.frame.size.height;
  double minX = 0, minY = 0, maxX = W, maxY = H;
  for (NSWindow* c in kids) {
    double dx = c.frame.origin.x - w.frame.origin.x;
    double dy = NSMaxY(w.frame) - NSMaxY(c.frame);
    minX = MIN(minX, dx); minY = MIN(minY, dy);
    maxX = MAX(maxX, dx + c.frame.size.width); maxY = MAX(maxY, dy + c.frame.size.height);
  }
  size_t cw = (size_t)ceil((maxX - minX) * sx), ch = (size_t)ceil((maxY - minY) * sx);
  if (!cw || !ch || cw > 32768 || ch > 32768) return main;
  CGContextRef ctx = CGBitmapContextCreate(NULL, cw, ch, 8, 0, CGColorSpaceCreateDeviceRGB(),
                                           (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
  if (!ctx) return main;
  gCapMinX = minX; gCapMinY = minY;
  double mw = CGImageGetWidth(main), mh = CGImageGetHeight(main);
  CGContextDrawImage(ctx, CGRectMake((0 - minX) * sx, ch - (0 - minY) * sx - mh, mw, mh), main);
  CGImageRelease(main);
  for (NSWindow* c in kids) {
    CGImageRef img = gCapture(CGRectNull, 1 << 3, (uint32_t)c.windowNumber, (1 << 0) | (retina ? 0 : (1 << 4)));
    if (!img) continue;
    // By-id capture comes back empty for bubble windows (their compositor surface is
    // not in WindowServer's by-id image): render the child's layer tree directly,
    // which rasterizes the same content in-process. Fall back to the capture above
    // when the layer renders nothing (detected by the caller via alpha sampling is
    // overkill; layer-backed Views windows render their content here).
    if (c.contentView.layer) {
      double csx = (double)CGImageGetWidth(img) / c.frame.size.width;
      size_t kw = (size_t)(c.frame.size.width * csx), kh = (size_t)(c.frame.size.height * csx);
      CGContextRef kctx = CGBitmapContextCreate(NULL, kw, kh, 8, 0, CGColorSpaceCreateDeviceRGB(),
                                                (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
      if (kctx) {
        CGContextScaleCTM(kctx, csx, csx);
        [c.contentView.layer renderInContext:kctx];
        CGImageRef rendered = CGBitmapContextCreateImage(kctx);
        CGContextRelease(kctx);
        if (rendered) { CGImageRelease(img); img = rendered; }
      }
    }
    double dx = c.frame.origin.x - w.frame.origin.x;
    double dy = NSMaxY(w.frame) - NSMaxY(c.frame);
    double iw = CGImageGetWidth(img), ih = CGImageGetHeight(img);
    CGContextDrawImage(ctx, CGRectMake((dx - minX) * sx, ch - (dy - minY) * sx - ih, iw, ih), img);
    CGImageRelease(img);
  }
  CGImageRef out = CGBitmapContextCreateImage(ctx);
  CGContextRelease(ctx);
  if (!out) { gCapMinX = 0; gCapMinY = 0; return NULL; }
  return out;
}
static CGImageRef Capture(NSWindow* w) { return CaptureAt(w, NO); }

// A PNG writer for window captures: filter None, zlib level 1, straight RGBA, the capture's ICC
// profile kept (iCCP). NSBitmapImageRep's PNG (adaptive filters, zlib's default level) cost ~4x
// the CPU to write and ~7x to decode for the drive's pixel checks.
static void PngChunk(NSMutableData* out, const char* type, const void* data, uint32_t len) {
  uint32_t be = CFSwapInt32HostToBig(len);
  [out appendBytes:&be length:4];
  uLong crc = crc32(0, (const Bytef*)type, 4);
  [out appendBytes:type length:4];
  if (len) { [out appendBytes:data length:len]; crc = crc32(crc, (const Bytef*)data, len); }
  be = CFSwapInt32HostToBig((uint32_t)crc);
  [out appendBytes:&be length:4];
}
static BOOL WritePng(CGImageRef img, NSString* path) {
  if (!img) return NO;
  size_t w = CGImageGetWidth(img), h = CGImageGetHeight(img);
  CGColorSpaceRef cs = CGImageGetColorSpace(img);
  if (!cs || CGColorSpaceGetModel(cs) != kCGColorSpaceModelRGB) cs = NULL;
  CGColorSpaceRef draw = cs ? CGColorSpaceRetain(cs) : CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
  // Straight (non-premultiplied) RGBA rows, each led by its filter byte (0, None).
  size_t stride = w * 4 + 1;
  NSMutableData* raw = [NSMutableData dataWithLength:stride * h];
  uint8_t* r = raw.mutableBytes;
  CGContextRef ctx = CGBitmapContextCreate(NULL, w, h, 8, w * 4, draw, kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
  if (!ctx) { CGColorSpaceRelease(draw); return NO; }
  CGContextSetBlendMode(ctx, kCGBlendModeCopy);
  CGContextDrawImage(ctx, CGRectMake(0, 0, w, h), img);
  const uint8_t* px = CGBitmapContextGetData(ctx);
  size_t bpr = CGBitmapContextGetBytesPerRow(ctx);
  for (size_t y = 0; y < h; y++) {
    uint8_t* o = r + y * stride;
    const uint8_t* s = px + y * bpr;
    *o++ = 0;
    memcpy(o, s, w * 4);
    for (size_t x = 0; x < w; x++, o += 4) {
      uint8_t a = o[3];
      if (a && a != 255) for (int c = 0; c < 3; c++) o[c] = (uint8_t)MIN(255, (o[c] * 255 + a / 2) / a);
    }
  }
  CGContextRelease(ctx);
  uLongf zlen = compressBound(raw.length);
  NSMutableData* z = [NSMutableData dataWithLength:zlen];
  if (compress2(z.mutableBytes, &zlen, r, raw.length, 1) != Z_OK) { CGColorSpaceRelease(draw); return NO; }
  NSMutableData* out = [NSMutableData dataWithCapacity:zlen + 4096];
  [out appendBytes:"\x89PNG\r\n\x1a\n" length:8];
  uint8_t ihdr[13];
  uint32_t bw = CFSwapInt32HostToBig((uint32_t)w), bh = CFSwapInt32HostToBig((uint32_t)h);
  memcpy(ihdr, &bw, 4); memcpy(ihdr + 4, &bh, 4);
  ihdr[8] = 8; ihdr[9] = 6; ihdr[10] = 0; ihdr[11] = 0; ihdr[12] = 0;
  PngChunk(out, "IHDR", ihdr, 13);
  CFDataRef icc = CGColorSpaceCopyICCData(draw);
  CGColorSpaceRelease(draw);
  if (icc) {
    // iCCP: a name, its NUL, method 0, then the zlib-compressed profile.
    uLongf il = compressBound(CFDataGetLength(icc));
    NSMutableData* chunk = [NSMutableData dataWithLength:5 + il];
    uint8_t* c = chunk.mutableBytes;
    memcpy(c, "icc\0\0", 5);
    if (compress2(c + 5, &il, CFDataGetBytePtr(icc), CFDataGetLength(icc), 9) == Z_OK) PngChunk(out, "iCCP", c, (uint32_t)(5 + il));
    CFRelease(icc);
  }
  PngChunk(out, "IDAT", z.bytes, (uint32_t)zlen);
  PngChunk(out, "IEND", NULL, 0);
  return [out writeToFile:path atomically:NO];
}

// What the window server returns when it has no picture of a window, or one taken before it drew: nothing, or one
// flat colour (all clear, all black, all white). Such a frame is no picture, and must not be saved as one.
static BOOL ImageIsBlank(CGImageRef img) {
  if (!img) return YES;
  size_t w = CGImageGetWidth(img), h = CGImageGetHeight(img);
  if (!w || !h) return YES;
  size_t bpr = CGImageGetBytesPerRow(img);
  if (CGImageGetBitsPerPixel(img) != 32 || bpr < w * 4) return NO;
  CFDataRef d = CGDataProviderCopyData(CGImageGetDataProvider(img));
  if (!d) return YES;
  const uint8_t* p = CFDataGetBytePtr(d);
  BOOL blank = YES;
  if (!p || CFDataGetLength(d) < (CFIndex)(h * bpr)) {
    blank = YES;
  } else {
    const uint8_t* first = p;
    for (size_t y = 0; y < h && blank; y++) {
      const uint8_t* row = p + y * bpr;
      for (size_t x = 0; x < w * 4; x++) {
        if (row[x] != first[x & 3]) { blank = NO; break; }
      }
    }
  }
  CFRelease(d);
  return blank;
}

// Vision over one crop; hits normalized to the crop ("text@nx,ny,nw,nh", origin top-left).
static NSString* OcrCrop(CGImageRef crop) {
  // Small glyphs read better scaled up on a plain background, but scale by size, not always up:
  // a small crop goes up so its height is ~96 px (in the 64-96 range Vision reads well), a big
  // crop is never blown up, and the longest side is capped at 4096 px so a wide crop (a
  // full-width row) stays a size Vision can read instead of a huge strip it rejects. Vision's
  // detection on a long thin strip is scale- and aspect-brittle (the same crop can return nothing
  // at one scale or aspect and read clean at another; measured on the address crop over repeated
  // captures), so an empty result retries at native size, then size-scaled on a canvas padded
  // (plain background, crop centred) to a sane aspect of at most 8:1, longest side still capped.
  size_t cw = CGImageGetWidth(crop), ch = CGImageGetHeight(crop);
  if (!cw || !ch) { CGImageRelease(crop); return @"(no crop)"; }
  size_t longest = cw > ch ? cw : ch;
  double primary = ch < 96 ? 96.0 / ch : 1.0;
  if (longest * primary > 4096) primary = 4096.0 / longest;
  double native = longest > 4096 ? 4096.0 / longest : 1.0;
  double scales[3] = {primary, native, primary};
  BOOL pads[3] = {NO, NO, YES};
  VNRecognizeTextRequest* req = nil;
  double attH = 1, attDh = 1, attPad = 0;  // canvas/crop geometry of the attempt whose results are used
  size_t prevW = 0, prevH = 0;
  for (int i = 0; i < 3; i++) {
    double scale = scales[i];
    size_t W = (size_t)(cw * scale + 0.5), Hd = (size_t)(ch * scale + 0.5);
    if (W < 1) W = 1;
    if (Hd < 1) Hd = 1;
    size_t H = pads[i] && W / 8 > Hd ? W / 8 : Hd;
    if (W == prevW && H == prevH) continue;  // identical image to the previous attempt
    prevW = W;
    prevH = H;
    attH = H;
    attDh = Hd;
    attPad = (H - Hd) / 2;
    CGContextRef ctx = CGBitmapContextCreate(NULL, W, H, 8, 0, CGColorSpaceCreateDeviceRGB(), (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
    CGContextDrawImage(ctx, CGRectMake(0, attPad, W, Hd), crop);
    CGImageRef big = CGBitmapContextCreateImage(ctx);
    CGContextRelease(ctx);
    req = [[VNRecognizeTextRequest alloc] init];
    req.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
    req.usesLanguageCorrection = NO;
    req.minimumTextHeight = 0.0;
    VNImageRequestHandler* h = [[VNImageRequestHandler alloc] initWithCGImage:big options:@{}];
    [h performRequests:@[ req ] error:nil];
    CGImageRelease(big);
    if (req.results.count) break;
  }
  CGImageRelease(crop);
  NSMutableArray* out = [NSMutableArray array];
  for (VNRecognizedTextObservation* o in req.results) {
    VNRecognizedText* t = [o topCandidates:1].firstObject;
    if (!t) continue;
    CGRect b = o.boundingBox;  // normalized, origin bottom-left, of the attempt's canvas
    double ny = ((1 - b.origin.y - b.size.height) * attH - attPad) / attDh;
    [out addObject:[NSString stringWithFormat:@"%@@%.4f,%.4f,%.4f,%.4f", [t.string stringByReplacingOccurrencesOfString:@"|" withString:@"/"], b.origin.x, ny,
                                              b.size.width, b.size.height * attH / attDh]];
  }
  return [out componentsJoinedByString:@"|"];
}

// Normalized hits from OcrCrop mapped back onto rect ("text@x,y,w,h"), the ocr command's format.
static NSString* OcrDenorm(NSString* hits, CGRect r) {
  if (!hits.length || [hits hasPrefix:@"("]) return hits;
  NSMutableArray* out = [NSMutableArray array];
  for (NSString* hit in [hits componentsSeparatedByString:@"|"]) {
    NSRange at = [hit rangeOfString:@"@" options:NSBackwardsSearch];
    if (at.location == NSNotFound) continue;
    NSArray* p = [[hit substringFromIndex:at.location + 1] componentsSeparatedByString:@","];
    if (p.count != 4) continue;
    double nx = ((NSString*)p[0]).doubleValue, ny = ((NSString*)p[1]).doubleValue, nw = ((NSString*)p[2]).doubleValue, nh = ((NSString*)p[3]).doubleValue;
    [out addObject:[NSString stringWithFormat:@"%@@%.0f,%.0f,%.0f,%.0f", [hit substringToIndex:at.location],
                     r.origin.x + nx * r.size.width, r.origin.y + ny * r.size.height, nw * r.size.width, nh * r.size.height]];
  }
  return [out componentsJoinedByString:@"|"];
}

// Text in a rect of the window (points, Rune view space), by Vision; "text@x,y,w,h" per hit.
// The crop is consumed by OcrCrop.
static NSString* Ocr(NSView* v, CGRect r) {
  CGImageRef img = Capture(v.window);
  if (!img) return @"(no capture)";
  double sx = gCapSx;
  // Clamp to the captured canvas (a union with child windows can extend past the
  // requested rect on either side); hit mapping below uses the clamped rect.
  CGRect canvasPt = CGRectMake(gCapMinX, gCapMinY, CGImageGetWidth(img) / sx, CGImageGetHeight(img) / sx);
  r = CGRectIntersection(r, canvasPt);
  if (NSIsEmptyRect(r)) { CGImageRelease(img); return @""; }
  CGImageRef crop = CGImageCreateWithImageInRect(img, CGRectMake((r.origin.x - gCapMinX) * sx, (r.origin.y - gCapMinY) * sx, r.size.width * sx, r.size.height * sx));
  CGImageRelease(img);
  if (!crop) return @"(no crop)";
  // A union canvas with a far-flung bubble is thousands of points wide; Vision needs
  // native-resolution tiles, not one downscaled strip. Tile in window points (each
  // recursive call re-captures, which is fine) and join the hits.
  if (CGImageGetWidth(crop) > 3000) {
    CGImageRelease(crop);
    NSMutableArray* parts = [NSMutableArray array];
    for (double tx = r.origin.x; tx < r.origin.x + r.size.width; tx += 1600) {
      CGRect sub = CGRectMake(tx, r.origin.y, MIN(2000, r.origin.x + r.size.width - tx), r.size.height);
      NSString* hits = Ocr(v, sub);
      if (hits.length) [parts addObject:hits];
    }
    return parts.count ? [parts componentsJoinedByString:@"|"] : @"";
  }
  return OcrDenorm(OcrCrop(crop), r);
}

// Text in a captured PNG file (image pixels; an optional rect crops it first), the ocr
// command's format — a flow reads the frames it filmed the same way it reads the live window.
static NSString* OcrFile(NSString* path, CGRect r) {
  CGImageSourceRef src = CGImageSourceCreateWithURL((__bridge CFURLRef)[NSURL fileURLWithPath:path], NULL);
  if (!src) return @"(no file)";
  CGImageRef img = CGImageSourceCreateImageAtIndex(src, 0, NULL);
  CFRelease(src);
  if (!img) return @"(no image)";
  CGRect whole = CGRectMake(0, 0, CGImageGetWidth(img), CGImageGetHeight(img));
  CGRect box = CGRectIsEmpty(r) ? whole : CGRectIntersection(r, whole);
  if (NSIsEmptyRect(box)) { CGImageRelease(img); return @""; }
  CGImageRef crop = CGImageCreateWithImageInRect(img, box);
  CGImageRelease(img);
  if (!crop) return @"(no crop)";
  return OcrDenorm(OcrCrop(crop), box);
}

// Captures the window every `ms` for `n` frames on a background queue (the app keeps drawing),
// writing <dir>/<prefix>-NNN.png and <dir>/<prefix>.times (ms since start per frame).
static dispatch_group_t gFrames;
// Why a recording stopped with no good picture, as frames-wait and frames-stop say it.
static NSString* gFramesError;
static void FramesFailed(NSString* why) {
  @synchronized([NSNull null]) { if (!gFramesError.length) gFramesError = [why copy]; }
}
static NSString* FramesError(void) { @synchronized([NSNull null]) { return gFramesError; } }
static void FramesBegan(void) { @synchronized([NSNull null]) { gFramesError = nil; } }
// A frame that is really the window, retried a few looks before the capture is called failed.
static CGImageRef GoodCapture(uint32_t wid, uint32_t flags, double pointerScale) {
  CGImageRef shot = NULL;
  for (int tries = 0; tries < 6; tries++) {
    shot = gCapture ? gCapture(CGRectNull, 1 << 3, wid, flags) : NULL;
    if (!ImageIsBlank(shot)) break;
    if (shot) { CGImageRelease(shot); shot = NULL; }
    usleep(2000);
  }
  if (!shot) return NULL;
  return WithPointer(shot, 0, 0, pointerScale);
}
// Open-ended capture (frames-open/frames-stop): runs until stopped, however long the action
// takes. gLastInputAt is the last input command's time (CACurrentMediaTime, 0 = none since
// frames-open), so frames-stop can report the recording's tail after its last input: a fixed
// frame count ended recordings seconds before long actions finished (2026-12-15).
static dispatch_group_t gOpenFrames;
static void Words(id e, NSMutableArray* into, int deep) {
  if (deep > 40 || into.count > 400) return;
  for (NSString* what in @[ @"accessibilityLabel", @"accessibilityTitle", @"accessibilityValue" ]) {
    id said = [e respondsToSelector:NSSelectorFromString(what)] ? [e valueForKey:what] : nil;
    if ([said isKindOfClass:NSString.class] && [said length] && ![into.lastObject isEqual:said]) [into addObject:said];
  }
  if ([e respondsToSelector:@selector(accessibilityChildren)]) for (id one in [e accessibilityChildren]) Words(one, into, deep + 1);
}
// The Mac's list of windows has no sheet: one on ours comes first.
static NSArray<NSWindow*>* Floats(NSView* v) {
  NSWindow* sheet = v.window.attachedSheet;
  return sheet ? [@[ sheet ] arrayByAddingObjectsFromArray:NSApp.orderedWindows] : NSApp.orderedWindows;
}
static id Called(id e, NSString* words, int deep) {
  if (deep > 40) return nil;
  for (NSString* what in @[ @"accessibilityLabel", @"accessibilityTitle" ])
    if ([e respondsToSelector:NSSelectorFromString(what)] && [words isEqual:[e valueForKey:what]] && [e respondsToSelector:@selector(accessibilityPerformPress)] &&
        [[e accessibilityRole] isEqual:NSAccessibilityButtonRole]) return e;
  if ([e respondsToSelector:@selector(accessibilityChildren)]) for (id one in [e accessibilityChildren]) { id got = Called(one, words, deep + 1); if (got) return got; }
  return nil;
}
static volatile int gFramesStop;
static double gFramesT0;
static double gLastInputAt;
static BOOL IsInputCmd(NSString* cmd) {
  static NSSet* s;
  if (!s) s = [NSSet setWithArray:@[ @"move", @"click", @"press", @"down", @"up", @"rclick", @"mclick", @"key", @"burst", @"floatkey", @"type", @"compose", @"paste", @"carry", @"let-go", @"erase", @"wheel", @"swipe", @"pinch", @"drag" ]];
  return [s containsObject:cmd];
}
// Writes the pictures of one recording while it goes on, a few at a time. All of them in memory until the end was 5 MB each: a
// thousand of a slow drag ended the browser this runs in (out of memory, 2026-12-25), which looked like the browser's own fault.
static void WriteFrame(CGImageRef img, dispatch_group_t all, dispatch_semaphore_t room, NSString* dir, NSString* prefix, NSUInteger i) {
  id held = (__bridge_transfer id)img;
  dispatch_semaphore_wait(room, DISPATCH_TIME_FOREVER);
  dispatch_group_async(all, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    @autoreleasepool {
      NSString* path = [dir stringByAppendingPathComponent:[NSString stringWithFormat:@"%@-%03lu.png", prefix, (unsigned long)i]];
      if (!WritePng((__bridge CGImageRef)held, path)) {
        [[NSFileManager defaultManager] removeItemAtPath:path error:NULL];
        FramesFailed([NSString stringWithFormat:@"frame %lu could not be written to %@", (unsigned long)i, path]);
      }
    }
    dispatch_semaphore_signal(room);
  });
}
static void Frames(NSView* v, int n, int ms, NSString* dir, NSString* prefix) {
  NSWindow* w = v.window;
  uint32_t wid = (uint32_t)w.windowNumber;
  FramesBegan();
  dispatch_group_t all = gFrames = dispatch_group_create();
  dispatch_group_async(all, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    dispatch_semaphore_t room = dispatch_semaphore_create(6);
    NSMutableArray* times = [NSMutableArray array];
    double t0 = CACurrentMediaTime();
    for (int i = 0; i < n; i++) {
      double due = t0 + i * ms / 1000.0;
      double now = CACurrentMediaTime();
      if (due > now) usleep((useconds_t)((due - now) * 1e6));
      CGImageRef img = GoodCapture(wid, (1 << 0) | (1 << 4), 1);
      if (!img) {
        FramesFailed(gCapture ? @"the window capture stayed blank (the window has not drawn)" : @"the window cannot be captured");
        break;
      }
      [times addObject:@((CACurrentMediaTime() - t0) * 1000)];
      WriteFrame(img, all, room, dir, prefix, times.count - 1);
    }
    [[times componentsJoinedByString:@"\n"] writeToFile:[dir stringByAppendingPathComponent:[prefix stringByAppendingString:@".times"]]
                                              atomically:NO encoding:NSUTF8StringEncoding error:nil];
  });
}

// Open-ended variant of Frames: captures every `ms` until frames-stop sets gFramesStop, then
// writes the same .times.
static void FramesOpen(NSView* v, int ms, NSString* dir, NSString* prefix, BOOL sharp) {
  if (gOpenFrames) {
    gFramesStop = 1;
    dispatch_group_wait(gOpenFrames, DISPATCH_TIME_FOREVER);
  }
  NSWindow* w = v.window;
  // The shown window's, looked up on the main thread for each picture: a space or Private switch swaps another in.
  __block uint32_t wid = (uint32_t)w.windowNumber;
  gFramesStop = 0;
  gLastInputAt = 0;
  FramesBegan();
  gFramesT0 = CACurrentMediaTime();
  double t0 = gFramesT0;
  dispatch_group_t all = gOpenFrames = dispatch_group_create();
  dispatch_group_async(all, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    dispatch_semaphore_t room = dispatch_semaphore_create(6);
    NSMutableArray* times = [NSMutableArray array];
    int i = 0;
    while (!gFramesStop) {
      double due = t0 + i * ms / 1000.0;
      double now = CACurrentMediaTime();
      if (due > now) usleep((useconds_t)((due - now) * 1e6));
      if (gFramesStop) break;
      dispatch_async(dispatch_get_main_queue(), ^{
        NSView* shown = Rune();
        if (!shown.window) return;
        // A swap hands the keys over, as on a screen: the window shown again asks where the pointer stands.
        if (wid != (uint32_t)shown.window.windowNumber) InProcessKey(shown.window);
        wid = (uint32_t)shown.window.windowNumber;
      });
      CGImageRef img = GoodCapture(wid, (1 << 0) | (sharp ? 1 << 3 : 1 << 4), sharp ? w.backingScaleFactor : 1);
      if (!img) {
        FramesFailed(gCapture ? @"the window capture stayed blank (the window has not drawn)" : @"the window cannot be captured");
        break;
      }
      [times addObject:@((CACurrentMediaTime() - t0) * 1000)];
      WriteFrame(img, all, room, dir, prefix, times.count - 1);
      i++;
    }
    [[times componentsJoinedByString:@"\n"] writeToFile:[dir stringByAppendingPathComponent:[prefix stringByAppendingString:@".times"]]
                                              atomically:NO encoding:NSUTF8StringEncoding error:nil];
  });
}

// ---- commands -----------------------------------------------------------------------------------

static NSMenu* gOpenMenu;  // the menu being tracked now (a context menu), set by its notifications

static NSString* Plain(NSString* title) {
  return [[title.lowercaseString stringByReplacingOccurrencesOfString:@"…" withString:@""]
      stringByReplacingOccurrencesOfString:@"..." withString:@""];
}

static BOOL Names(NSString* title, NSString* want) {
  NSString* t = Plain(title);
  for (NSString* word in [want componentsSeparatedByString:@" "])
    if (word.length && [t rangeOfString:word].location == NSNotFound) return NO;
  return YES;
}

static void Fill(NSMenu* menu) {
  if ([menu.delegate respondsToSelector:@selector(menuNeedsUpdate:)]) [menu.delegate menuNeedsUpdate:menu];
  [menu update];
}

// Every word of `want` in the title; a `>` steps into the submenu named before it.
static void FindItem(NSMenu* menu, NSString* want, NSMenu** in, NSInteger* at) {
  NSRange step = [want rangeOfString:@">"];
  if (step.location != NSNotFound) {
    NSString* head = [[want substringToIndex:step.location] stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet];
    NSString* rest = [[want substringFromIndex:step.location + 1] stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet];
    for (NSInteger i = 0; i < menu.numberOfItems && *at < 0; i++) {
      NSMenuItem* it = [menu itemAtIndex:i];
      if (it.hasSubmenu) {
        Fill(it.submenu);
        if (Names(it.title, head)) FindItem(it.submenu, rest, in, at);
        else FindItem(it.submenu, want, in, at);
      }
    }
    return;
  }
  for (NSInteger i = 0; i < menu.numberOfItems && *at < 0; i++) {
    NSMenuItem* it = [menu itemAtIndex:i];
    if (it.enabled && !it.hasSubmenu && Names(it.title, want)) { *in = menu; *at = i; return; }
    if (it.hasSubmenu) {
      Fill(it.submenu);
      FindItem(it.submenu, want, in, at);
    }
  }
}

static NSString* Sound(void);
static NSString* Run(NSString* cmd, NSArray<NSString*>* a, NSString** err) {
  if (IsInputCmd(cmd)) gLastInputAt = CACurrentMediaTime();
  NSView* v = Rune();
  void* host = HostOf(v);
  if ([cmd isEqualToString:@"ping"]) {
    if (!v || !host) { *err = @"no Rune view yet"; return nil; }
    return [NSString stringWithFormat:@"wid=%ld pid=%d capture=%d syms=%d", (long)v.window.windowNumber, getpid(), gCapture != NULL, gFind != NULL];
  }
  // With no window open the menu bar is still there, and so is the app.
  // And one whose interface gave up has only what is over it.
  BOOL bare = [cmd isEqualToString:@"menu"] || [cmd isEqualToString:@"windows"] || [cmd isEqualToString:@"shot"] || [cmd hasPrefix:@"float-"];
  if ((!v || !host) && !bare) { *err = @"no Rune view"; return nil; }
  if (!gFind) { *err = @"host symbols not resolved"; return nil; }
  float x = 0, y = 0, r[4] = {0};
  if ([cmd isEqualToString:@"find"]) {
    if (!gFind(host, a[0].UTF8String, &x, &y)) { *err = [@"absent " stringByAppendingString:a[0]]; return nil; }
    return [NSString stringWithFormat:@"%.1f %.1f", x, y];
  }
  if ([cmd isEqualToString:@"rect"]) {
    if (!gRect(host, a[0].UTF8String, r)) { *err = [@"absent " stringByAppendingString:a[0]]; return nil; }
    return [NSString stringWithFormat:@"%.1f %.1f %.1f %.1f", r[0], r[1], r[2], r[3]];
  }
  if ([cmd isEqualToString:@"state"]) {
    char buf[4096];
    gState(host, buf, sizeof buf);
    return @(buf);
  }
  if ([cmd isEqualToString:@"fault"]) {  // a real fault in the interface: a step that has no room for its answer
    if (!gStep) { *err = @"no shell_step"; return nil; }
    gStep(host, r, 1);
    return @"faulted";
  }
  if ([cmd isEqualToString:@"offscreen"]) return Offscreen(v.window);
  if ([cmd isEqualToString:@"frame"]) {  // the app window's frame in screen points (bottom-left origin): x y w h
    NSRect f = v.window.frame;
    return [NSString stringWithFormat:@"%.0f %.0f %.0f %.0f", f.origin.x, f.origin.y, f.size.width, f.size.height];
  }
  if ([cmd isEqualToString:@"children"]) {  // the app window's child windows (bubbles, popups): class:visible:x,y,wxh:alpha, screen points
    NSMutableArray* out = [NSMutableArray array];
    for (NSWindow* c in v.window.childWindows) {
      NSRect f = c.frame;
      [out addObject:[NSString stringWithFormat:@"%@:%d:%.0f,%.0f,%.0fx%.0f:a%.2f", NSStringFromClass([c class]), c.isVisible,
                                                f.origin.x, f.origin.y, f.size.width, f.size.height, c.alphaValue]];
    }
    return out.count ? [out componentsJoinedByString:@" "] : @"none";
  }
  // pagedrag: the system drag a page last asked for (DBeginDrag held it), "none" when there was none.
  if ([cmd isEqualToString:@"pagedrag"]) {
    NSString* was = gPageDrag ?: @"none";
    gPageDrag = nil;
    return was;
  }
  // pointer [drawn]: the pointer a person would see now, and what it was since the last ask. `drawn`: from now on it is in
  // the pictures too.
  if ([cmd isEqualToString:@"pointer"]) {
    if (a.count) gDrawPointer = YES;
    NSString* was = [gCursorsSet componentsJoinedByString:@", "] ?: @"";
    [gCursorsSet removeAllObjects];
    return [NSString stringWithFormat:@"%@ (%@)", CursorName(gCursor), was];
  }
  if ([cmd isEqualToString:@"title"]) return v.window.title ?: @"";
  if ([cmd isEqualToString:@"size"]) return [NSString stringWithFormat:@"%.0f %.0f", v.bounds.size.width, v.bounds.size.height];
  if ([cmd isEqualToString:@"resize"]) {  // resize W H: the window at that size, its top left corner where it was
    NSRect f = v.window.frame;
    double w = a[0].doubleValue, h = a[1].doubleValue;
    [v.window setFrame:NSMakeRect(f.origin.x, NSMaxY(f) - h, w, h) display:YES];
    return [NSString stringWithFormat:@"%.0f %.0f", v.window.frame.size.width, v.window.frame.size.height];
  }
  if ([cmd isEqualToString:@"views"]) {  // the window's view tree: class, frame, hidden, layer class
    NSMutableString* out = [NSMutableString string];
    __block void (^walk)(NSView*, int);
    __block __weak void (^weak)(NSView*, int);
    weak = walk = ^(NSView* n, int depth) {
      [out appendFormat:@"%*s%@ %@%@ %@|", depth * 2, "", NSStringFromClass(n.class), NSStringFromRect(n.frame), n.hidden ? @" hidden" : @"",
                        n.layer ? NSStringFromClass(n.layer.class) : @"-"];
      if (depth < 8) for (NSView* c in n.subviews) weak(c, depth + 1);
    };
    walk(v.window.contentView.superview, 0);
    return out;
  }
  if ([cmd isEqualToString:@"layers"]) {  // layers CLASS: the layer trees of every view of that class
    NSMutableString* out = [NSMutableString string];
    __block void (^lw)(CALayer*, int);
    __block __weak void (^lweak)(CALayer*, int);
    lweak = lw = ^(CALayer* l, int depth) {
      [out appendFormat:@"%*s%@ %@ op=%.2f%@%@|", depth * 2, "", NSStringFromClass(l.class), NSStringFromRect(l.frame), l.opacity,
                        l.hidden ? @" hidden" : @"", l.contents ? @" contents" : @""];
      if (depth < 10) for (CALayer* c in l.sublayers) lweak(c, depth + 1);
    };
    NSMutableArray* stack = [NSMutableArray arrayWithObject:v.window.contentView.superview];
    while (stack.count) {
      NSView* n = stack.lastObject; [stack removeLastObject];
      if ([NSStringFromClass(n.class) isEqualToString:a[0]]) { [out appendFormat:@"%@:|", NSStringFromClass(n.class)]; lw(n.layer, 1); }
      [stack addObjectsFromArray:n.subviews];
    }
    return out;
  }
  if ([cmd isEqualToString:@"lights"]) {  // the window's real close/minimise/zoom buttons, top-left points
    NSMutableArray* out = [NSMutableArray array];
    for (NSNumber* k in @[ @(NSWindowCloseButton), @(NSWindowMiniaturizeButton), @(NSWindowZoomButton) ]) {
      NSButton* b = [v.window standardWindowButton:(NSWindowButton)k.integerValue];
      if (!b || b.hidden) { [out addObject:@"-"]; continue; }
      NSRect r = [v convertRect:b.bounds fromView:b];
      if (!v.isFlipped) r.origin.y = v.bounds.size.height - NSMaxY(r);
      [out addObject:[NSString stringWithFormat:@"%.0f,%.0f,%.0f,%.0f", r.origin.x, r.origin.y, r.size.width, r.size.height]];
    }
    return [out componentsJoinedByString:@" "];
  }
  // link URL: a link pressed in another app. macOS hands it to the app this way; `open` would ask the Mac which app that is.
  if ([cmd isEqualToString:@"link"]) {
    [NSApp.delegate application:NSApp openURLs:@[ [NSURL URLWithString:a[0]] ]];
    return @"link";
  }
  // away: the person goes to another app; the next key or back brings them back.
  if ([cmd isEqualToString:@"away"]) { InProcessKey(nil); return @"away"; }
  if ([cmd isEqualToString:@"back"]) { InProcessKey(v.window); return @"back"; }
  if ([cmd isEqualToString:@"responder"]) return NSStringFromClass([v.window.firstResponder class]);
  // has-keys: the view the window's keys go to: which one of its class it is, where it is and whether it is on screen.
  if ([cmd isEqualToString:@"has-keys"]) {
    NSResponder* has = v.window.firstResponder;
    if (![has isKindOfClass:NSView.class]) return NSStringFromClass([has class]);
    NSView* it = (NSView*)has;
    NSRect r = [it convertRect:it.bounds toView:nil];
    return [NSString stringWithFormat:@"%@ %p %.0fx%.0f at %.0f,%.0f%@", NSStringFromClass([it class]), it, r.size.width, r.size.height, r.origin.x, r.origin.y,
                                      it.isHiddenOrHasHiddenAncestor ? @" hidden" : @""];
  }
  // floatkey <mods|-> <char> [keycode]: a key delivered the OS way to the frontmost other window
  // (a Chromium bubble or menu Intra opened), which a person's window server makes key when it
  // shows; the drive keeps Intra's window "key" (InProcessKey), so without this a bubble never
  // hears its Escape. Intra's window is key again half a second after. "none" when no other window is up.
  // float-key-window: that window is the key one from now, until a press on ours or `key-window`.
  if ([cmd isEqualToString:@"floatkey"] || [cmd isEqualToString:@"float-key-window"]) {
    NSWindow* top = NSApp.modalWindow ?: v.window.attachedSheet;  // a dialog holds the keys
    if (!top)
      for (NSWindow* w in NSApp.orderedWindows)
        if (w.isVisible && w != v.window) { top = w; break; }
    if (!top) return @"none";
    if ([cmd isEqualToString:@"float-key-window"]) { InProcessKey(top); return NSStringFromClass([top class]); }
    NSString* c = a[1];
    unsigned short code = a.count > 2 ? (unsigned short)a[2].intValue : CodeFor(c);
    if ([c isEqualToString:@"esc"]) c = @"\x1b", code = 53;
    else if ([c isEqualToString:@"enter"]) c = @"\r", code = 36;
    if (code == NO_KEY) { *err = [@"no key for " stringByAppendingString:c]; return nil; }
    NSEventModifierFlags mods = [a[0] isEqualToString:@"-"] ? 0 : ParseMods(a[0]);
    InProcessKey(top);
    DropGlobeKeys(NSApp.mainMenu);
    NSEventType ts[2] = {NSEventTypeKeyDown, NSEventTypeKeyUp};
    for (int k = 0; k < 2; k++) {
      NSEvent* e = [NSEvent keyEventWithType:ts[k] location:NSZeroPoint modifierFlags:mods timestamp:NSProcessInfo.processInfo.systemUptime
                                windowNumber:top.windowNumber context:nil characters:c charactersIgnoringModifiers:Ignoring(c, mods)
                                   isARepeat:NO keyCode:code];
      // Enter presses a dialog's default button.
      if (k == 0 && code == 36 && top.defaultButtonCell) { [top.defaultButtonCell performClick:nil]; break; }
      [NSApp sendEvent:e];
    }
    // A page answers a key later, and only then does the menu bar get it: the float stays key until.
    NSWindow* main = v.window;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC / 2), dispatch_get_main_queue(), ^{ if (gKeyWin == top) InProcessKey(main); });
    return NSStringFromClass([top class]);
  }
  // float-says: the words of the frontmost other window, as VoiceOver gets them. "none" when no other window is up.
  if ([cmd isEqualToString:@"float-says"]) {
    for (NSWindow* w in Floats(v))
      if (w.isVisible && w != v.window && w.frame.size.width > 200) {
        NSMutableArray* words = [NSMutableArray array];
        Words(w.contentView, words, 0);
        return [words componentsJoinedByString:@" | "];
      }
    return @"none";
  }
  // float-press WORDS: presses what is called that in the frontmost other window, as VoiceOver does.
  if ([cmd isEqualToString:@"float-press"]) {
    for (NSWindow* w in Floats(v))
      if (w.isVisible && w != v.window && w.frame.size.width > 200) {
        id e = Called(w.contentView, [a componentsJoinedByString:@" "], 0);
        return !e ? @"none" : [e accessibilityPerformPress] ? @"pressed" : @"refused";
      }
    return @"none";
  }
  // panel: the open or save panel the app or a page has up. panel cancel, or `key - esc`: nothing is chosen. panel choose PATH: that file
  // is (several: one `|` between them). What the Mac's panel would not let a person choose is refused, and it waits on.
  if ([cmd isEqualToString:@"panel"]) {
    if (!a.count) return TellPanel();
    if (!gPanel) { *err = @"no panel is up"; return nil; }
    if ([a[0] isEqualToString:@"cancel"]) { AnswerPanel(nil); return @"cancelled"; }
    NSMutableArray<NSURL*>* files = [NSMutableArray array];
    if ([a[0] isEqualToString:@"choose"])
      for (NSString* path in [[[a subarrayWithRange:NSMakeRange(1, a.count - 1)] componentsJoinedByString:@" "] componentsSeparatedByString:@"|"])
        if (path.isAbsolutePath) [files addObject:[NSURL fileURLWithPath:path]];
    if (!files.count) { *err = @"panel cancel, or panel choose /a/path[|/another]"; return nil; }
    if ((*err = RefuseFiles(files))) return nil;
    AnswerPanel(files);
    return [NSString stringWithFormat:@"chose %lu", (unsigned long)files.count];
  }
  // windows: the app's windows other than Intra's that are really presented (a Chromium bubble,
  // menu or prompt) - visible, opaque and with a frame - as "class:key:frame:alpha" each (frame
  // x,y,wxh in points), "none" when there are none. A window at alpha 0 or with no frame draws
  // nothing into any shot: a switched profile's and a closed PiP's NSWindow linger that way, and
  // counting them failed the flows after them for a window nobody could see.
  if ([cmd isEqualToString:@"windows"]) {
    // `windows all`: those the drive holds at alpha 0 on a display too, each with its title.
    BOOL all = a.count && [a[0] isEqualToString:@"all"];
    NSMutableArray* out = [NSMutableArray array];
    for (NSWindow* w in NSApp.windows)
      if (w.isVisible && w != v.window && (all || w.alphaValue > 0.01) && w.frame.size.width > 1 && w.frame.size.height > 1) {
        NSRect f = w.frame;
        [out addObject:[NSString stringWithFormat:@"%@:%d:%.0f,%.0f,%.0fx%.0f:a%.2f%@", NSStringFromClass([w class]), w.isKeyWindow,
                                                  f.origin.x, f.origin.y, f.size.width, f.size.height, w.alphaValue, all ? [@":" stringByAppendingString:w.title ?: @""] : @""]];
      }
    return out.count ? [out componentsJoinedByString:@" "] : @"none";
  }
  // other-window: Intra's next window has the keys and is the one driven, as after Cmd-`. None comes forward: all are off every display.
  if ([cmd isEqualToString:@"other-window"]) {
    NSMutableArray<NSWindow*>* all = [NSMutableArray array];
    for (NSWindow* w in NSApp.windows)
      if (w.isVisible && FindRune(w.contentView.superview ?: w.contentView)) [all addObject:w];
    NSUInteger at = [all indexOfObject:v.window];
    if (all.count < 2 || at == NSNotFound) { *err = @"there is one window"; return nil; }
    NSWindow* last = all[(at + 1) % all.count];
    gPicked = last;
    InProcessKey(last);
    return last.title;
  }
  // menu [dock:] <words>[ > <words>]: performs the item whose title holds every word (case and the
  // ellipsis ignored; `>` steps into the submenu named before it) in the context menu that is
  // open, else in the menu bar, or in the Dock's menu with `dock:`, as a person's pick does.
  if ([cmd isEqualToString:@"menu"]) {
    NSString* want = [a componentsJoinedByString:@" "].lowercaseString;
    NSMenu* open = gOpenMenu;
    BOOL dock = [want hasPrefix:@"dock:"];
    if (dock) {
      want = [[want substringFromIndex:5] stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet];
      id<NSApplicationDelegate> app = NSApp.delegate;
      open = [app respondsToSelector:@selector(applicationDockMenu:)] ? [app applicationDockMenu:NSApp] : nil;
      if (!open) { *err = @"no Dock menu"; return nil; }
      Fill(open);
    }
    NSMenu* in = nil;
    NSInteger at = -1;
    if (open) FindItem(open, want, &in, &at);
    if (at < 0 && !dock) FindItem(NSApp.mainMenu, want, &in, &at);
    if (at < 0) { *err = [@"no menu item " stringByAppendingString:want]; return nil; }
    NSMenuItem* item = [in itemAtIndex:at];
    if (in.autoenablesItems) [in update];
    NSString* title = item.enabled ? item.title : [item.title stringByAppendingString:@" is grey"];
    SEL dispatch = NSSelectorFromString(@"commandDispatch:");
    if (dock && [NSApp.delegate respondsToSelector:dispatch]) {
      // The Dock's own action activates the app first (a person's click on the Dock does);
      // the drive stays in the background and sends the command it dispatches.
      ((void (*)(id, SEL, id))objc_msgSend)(NSApp.delegate, dispatch, item);
    } else {
      [in performActionForItemAtIndex:at];
    }
    if (open && !dock) [open cancelTracking];
    return [NSString stringWithFormat:@"%@ (%@)", title, dock ? @"Dock menu" : open ? @"open menu" : @"menu bar"];
  }
  if ([cmd isEqualToString:@"key-window"]) { InProcessKey(v.window); return [NSString stringWithFormat:@"isKey=%d", v.window.isKeyWindow]; }
  if ([cmd isEqualToString:@"hit"]) return [NSString stringWithFormat:@"%u", gHit(host, a[0].floatValue, a[1].floatValue)];
  if ([cmd isEqualToString:@"window-info"]) {
    NSWindow* w = v.window;
    // Chromium's manual occlusion flag (a category on NSWindow), when it has one.
    BOOL occ = [w respondsToSelector:@selector(isOccluded)] ? ((BOOL (*)(id, SEL))objc_msgSend)(w, sel_registerName("isOccluded")) : NO;
    return [NSString stringWithFormat:@"occlusionState=%lu occ=%d visible=%d mini=%d key=%d main=%d screen=%@ alpha=%.2f",
                                      (unsigned long)w.occlusionState, occ, w.isVisible, w.isMiniaturized, w.isKeyWindow, w.isMainWindow,
                                      w.screen ? w.screen.localizedName : @"nil", w.alphaValue];
  }
  // drag <x1> <y1> <x2> <y2> [steps] [ms]: press at the first point, dragged events to the second
  // (10 steps 30 ms apart unless given: a filmed drag goes slower so its lift shows), release.
  // A host frame runs between the steps, as a display tick would for a real hand: the runtime
  // only turns a press into drag phases across frames (s101cover: without them, no phase).
  if ([cmd isEqualToString:@"drag"]) {
    double x1 = a[0].doubleValue, y1 = a[1].doubleValue, x2 = a[2].doubleValue, y2 = a[3].doubleValue;
    Mouse(v, NSEventTypeMouseMoved, x1, y1, 0);
    Frame(v);
    Mouse(v, NSEventTypeLeftMouseDown, x1, y1, 0);
    Frame(v);
    int steps = a.count > 4 ? MAX(1, a[4].intValue) : 10, ms = a.count > 5 ? MAX(0, a[5].intValue) : 30;
    for (int i = 1; i <= steps; i++) {
      Mouse(v, NSEventTypeLeftMouseDragged, x1 + (x2 - x1) * i / (double)steps, y1 + (y2 - y1) * i / (double)steps, 0);
      Frame(v);
      [CATransaction flush];  // present it: the main queue is held here, so nothing else would
      usleep(ms * 1000);  // a hand takes time: the gesture arena reads an instant drag as a tap
    }
    Mouse(v, NSEventTypeLeftMouseUp, x2, y2, 0);
    Frame(v);
    return [NSString stringWithFormat:@"%.1f %.1f -> %.1f %.1f", x1, y1, x2, y2];
  }
  // wheel <x> <y> <dy> [cmd|ctrl]: a scroll at the point, handed to the view under it; with a
  // modifier held around it (flagsChanged first, the way the host reads modifiers) for the
  // board's wheel-zoom. The event is made from a CGEvent object and delivered in-process only.
  if ([cmd isEqualToString:@"wheel"]) {
    double x = a[0].doubleValue, y = a[1].doubleValue, dy = a[2].doubleValue;
    NSEventModifierFlags mods = a.count > 3 ? ParseMods(a[3]) : 0;
    NSPoint wp = WinPt(v, x, y);
    NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:wp fromView:nil]];
    if (!hitv) hitv = v;
    // The host reads held modifiers from every pointer event (and flagsChanged, which no
    // in-process factory will mint): a moved event carrying them sets the tracked state.
    void (^flags)(NSEventModifierFlags) = ^(NSEventModifierFlags m) { Mouse(v, NSEventTypeMouseMoved, x, y, m); };
    flags(mods);  // the wheel lands where the pointer is: always move there first
    NSEvent* e = WheelEvent(wp, dy, mods, NO);
    if (e && [hitv respondsToSelector:@selector(scrollWheel:)]) [hitv scrollWheel:e];
    Frame(v);
    if (mods) flags(0);
    gPointer = NSMakePoint(x, y);
    return [NSString stringWithFormat:@"%.1f %.1f dy=%.1f %@:{%@}", x, y, dy, mods ? a[3] : @"-", NSStringFromClass(hitv.class)];
  }
  // swipe <x> <y> <dx> [ms]: two fingers move <dx> points across at the point, in 24 steps 16 ms apart, rest there <ms> and lift.
  if ([cmd isEqualToString:@"swipe"]) {
    double x = a[0].doubleValue, y = a[1].doubleValue, dx = a[2].doubleValue;
    NSPoint wp = WinPt(v, x, y);
    NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:wp fromView:nil]];
    if (!hitv) hitv = v;
    Mouse(v, NSEventTypeMouseMoved, x, y, 0);
    // As long as a hand takes, each step presented: a recording made meanwhile shows the way.
    for (int i = 0; i < 24; i++) {
      [hitv scrollWheel:SwipeEvent(wp, dx / 24, i == 0 ? 1 : 2)];
      Frame(v);
      [CATransaction flush];
      usleep(16000);
    }
    // The fingers rest where they are, as long as asked, and lift.
    if (a.count > 3) usleep(a[3].intValue * 1000);
    [hitv scrollWheel:SwipeEvent(wp, 0, 4)];
    Frame(v);
    gPointer = NSMakePoint(x, y);
    return [NSString stringWithFormat:@"%.1f %.1f dx=%.1f", x, y, dx];
  }
  // pinch <x> <y> <scale> [steps] [ms] [begin|on|end]: two fingers at the point make it <scale> times as large, in 10 steps
  // 8 ms apart unless given, and lift. The events are the trackpad's own kind, handed to the view under it. A page of the web
  // answers between steps, and none can while a command runs: `begin`, `on` and `end` are one step each of one pinch.
  if ([cmd isEqualToString:@"pinch"]) {
    double x = a[0].doubleValue, y = a[1].doubleValue, scale = fmax(a[2].doubleValue, 0.01);
    int steps = a.count > 3 ? MAX(1, a[3].intValue) : 10, ms = a.count > 4 ? MAX(0, a[4].intValue) : 8;
    NSString* part = a.count > 5 ? a[5] : nil;
    int first = part && ![part isEqualToString:@"begin"], last = part && ![part isEqualToString:@"end"] ? steps : steps + 1;
    if (!first) MoveTo(v, x, y);
    NSPoint wp = WinPt(v, x, y);
    NSView* frame = v.window.contentView.superview;
    NSView* hitv = [frame hitTest:[frame convertPoint:wp fromView:nil]] ?: v;
    double by = pow(scale, 1.0 / steps) - 1.0;
    for (int i = first; i <= last; i++) {
      NSEvent* e = Magnify(v, wp, i == 0 || i > steps ? 0.0 : by, i == 0 ? 1 : i > steps ? 4 : 2);
      if (!e) { *err = @"no magnify event"; return nil; }
      [hitv magnifyWithEvent:e];
      Frame(v);
      [CATransaction flush];
      usleep(ms * 1000);
    }
    return [NSString stringWithFormat:@"%.1f %.1f scale=%.2f {%@}", x, y, scale, NSStringFromClass(hitv.class)];
  }
  // move <key>|<x> <y>: the pointer travels there (hover), nothing pressed. click, press, down
  // and up take a trailing modifier word (`click <key> cmd`): the press carries it, as a ⌘-click does.
  // rclick / mclick <key | x y>: a right (context menu) or wheel-button (button 2) press and
  // release, through the window as a left press goes (Press).
  if ([cmd isEqualToString:@"rclick"] || [cmd isEqualToString:@"mclick"]) {
    if (a.count == 1) {
      if (!gFind(host, a[0].UTF8String, &x, &y)) { *err = [@"absent " stringByAppendingString:a[0]]; return nil; }
    } else {
      x = a[0].floatValue, y = a[1].floatValue;
    }
    BOOL right = [cmd isEqualToString:@"rclick"];
    MoveTo(v, x, y);
    NSPoint p = WinPt(v, x, y);
    NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:p fromView:nil]];
    if (!hitv) { *err = @"nothing under the point"; return nil; }
    for (int up = 0; up < 2; up++) {
      NSEventType t = right ? (up ? NSEventTypeRightMouseUp : NSEventTypeRightMouseDown)
                            : (up ? NSEventTypeOtherMouseUp : NSEventTypeOtherMouseDown);
      NSEvent* e = [NSEvent mouseEventWithType:t location:p modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime
                                  windowNumber:v.window.windowNumber context:nil eventNumber:0 clickCount:1 pressure:up ? 0 : 1];
      if (!right) {
        CGEventRef c = CGEventCreateCopy(e.CGEvent);
        CGEventSetIntegerValueField(c, kCGMouseEventButtonNumber, 2);
        e = [NSEvent eventWithCGEvent:c];
        CFRelease(c);
      }
      Press(v.window, e);
      Frame(v);
    }
    return [NSString stringWithFormat:@"%.1f %.1f %@", x, y, NSStringFromClass(hitv.class)];
  }
  if ([cmd isEqualToString:@"move"] || [cmd isEqualToString:@"click"] || [cmd isEqualToString:@"press"] || [cmd isEqualToString:@"down"] || [cmd isEqualToString:@"up"]) {
    NSEventModifierFlags mods = 0;
    if (a.count == 2 || a.count == 3) {
      NSString* last = a.lastObject;
      BOOL word = [last rangeOfString:@"^(cmd|shift|alt|ctrl)(\\+(cmd|shift|alt|ctrl))*$" options:NSRegularExpressionSearch].location != NSNotFound;
      NSEventModifierFlags m = word ? ParseMods(last) : 0;
      if (m) { mods = m; a = [a subarrayWithRange:NSMakeRange(0, a.count - 1)]; }
    }
    if (a.count == 1) {
      if (!gFind(host, a[0].UTF8String, &x, &y)) { *err = [@"absent " stringByAppendingString:a[0]]; return nil; }
    } else {
      x = a[0].floatValue, y = a[1].floatValue;
    }
    if ([cmd isEqualToString:@"move"]) { MoveTo(v, x, y); return [NSString stringWithFormat:@"%.1f %.1f", x, y]; }
    // down/up split a press so hclick can hold it across frames (a tap spans frames, as a hand's does).
    if ([cmd isEqualToString:@"down"]) {
      if (mods) Mouse(v, NSEventTypeMouseMoved, x, y, mods);
      Mouse(v, NSEventTypeLeftMouseDown, x, y, mods);
      NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:WinPt(v, x, y) fromView:nil]];
      return [NSString stringWithFormat:@"%.1f %.1f %@", x, y, NSStringFromClass(hitv.class)];
    }
    if ([cmd isEqualToString:@"up"]) {
      Mouse(v, NSEventTypeLeftMouseUp, x, y, mods);
      if (mods) Mouse(v, NSEventTypeMouseMoved, x, y, 0);
      NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:WinPt(v, x, y) fromView:nil]];
      return [NSString stringWithFormat:@"%.1f %.1f %@", x, y, NSStringFromClass(hitv.class)];
    }
    // click/press: already hovered by the caller (a person moves first); press is down+up here.
    if (mods) Mouse(v, NSEventTypeMouseMoved, x, y, mods);  // the host reads held modifiers from pointer events
    Mouse(v, NSEventTypeLeftMouseDown, x, y, mods);
    Mouse(v, NSEventTypeLeftMouseUp, x, y, mods);
    if (mods) Mouse(v, NSEventTypeMouseMoved, x, y, 0);
    NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:WinPt(v, x, y) fromView:nil]];
    return [NSString stringWithFormat:@"%.1f %.1f %@", x, y, NSStringFromClass(hitv.class)];
  }
  // lost-up: the held button comes up and the app never hears it (a drag the system took, the app hidden).
  if ([cmd isEqualToString:@"lost-up"]) { gHeld = 0; return @"up"; }
  // menu-ran: the menu items that ran since the last ask, "none" when none did.
  if ([cmd isEqualToString:@"menu-ran"]) {
    static NSMutableArray* ran;
    if (!ran) {
      ran = [NSMutableArray array];
      [NSNotificationCenter.defaultCenter addObserverForName:NSMenuDidSendActionNotification object:nil queue:nil usingBlock:^(NSNotification* n) {
        [ran addObject:[n.userInfo[@"MenuItem"] title] ?: @"?"];
      }];
    }
    NSString* was = ran.count ? [ran componentsJoinedByString:@", "] : @"none";
    [ran removeAllObjects];
    return was;
  }
  // menu-chords [all]: every main menu item a person sees that carries a chord, or every one, as "mods:key|enabled|action|tag|title|menu",
  // validated the way opening its menu validates it.
  if ([cmd isEqualToString:@"menu-chords"]) {
    InProcessKey(v.window);
    NSMutableArray* out = [NSMutableArray array];
    MenuChords(NSApp.mainMenu, out, [a.firstObject isEqualToString:@"all"]);
    return [out componentsJoinedByString:@";;"];
  }
  // hold <mods> <char> <n>: a chord held down: once, then <n> - 1 repeats, 60 ms apart as macOS sends them. Each goes to the window
  // that is key by then, which is another one when the first closed its own. What `key-window` or `float-key-window` named has them first.
  if ([cmd isEqualToString:@"hold"]) {
    unsigned short code = CodeFor(a[1]);
    if (code == NO_KEY) { *err = [@"no key for " stringByAppendingString:a[1]]; return nil; }
    NSEventModifierFlags mods = ParseMods(a[0]);
    NSWindow* main = v.window;
    int times = a[2].intValue;
    DropGlobeKeys(NSApp.mainMenu);
    if (!gKeyWin) InProcessKey(main);
    for (int k = 0; k <= times; k++)
      dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)k * 60 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
        if (!gKeyWin.isVisible) InProcessKey(main);
        if (k < times) KbDown(gKeyWin, mods, code, k > 0);
        else KbUp(gKeyWin, mods, code);
      });
    return NSStringFromClass([gKeyWin class]);
  }
  // strokes <text>: each character by the keys a hand presses for it on this Mac: an accent is its dead key and then its letter, which
  // the Mac's own input method puts together. A character this keyboard has no keys for is an error.
  if ([cmd isEqualToString:@"strokes"]) {
    NSString* text = [a componentsJoinedByString:@" "];
    __block NSString* none = nil;
    [text enumerateSubstringsInRange:NSMakeRange(0, text.length) options:NSStringEnumerationByComposedCharacterSequences
                          usingBlock:^(NSString* c, NSRange r, NSRange e, BOOL* stop) { if (![c isEqualToString:@" "] && !KbStrokes(c)) none = c, *stop = YES; }];
    if (none) { *err = [@"no key for " stringByAppendingString:none]; return nil; }
    InProcessKey(v.window);
    [text enumerateSubstringsInRange:NSMakeRange(0, text.length) options:NSStringEnumerationByComposedCharacterSequences
                          usingBlock:^(NSString* c, NSRange r, NSRange e, BOOL* stop) {
      if ([c isEqualToString:@" "]) KbPress(v.window, 0, kVK_Space);
      else for (NSNumber* s in KbStrokes(c)) KbPress(v.window, KbHeld(s.unsignedLongValue), KbCode(s.unsignedLongValue));
      Frame(v);
    }];
    return NSStringFromClass([v.window.firstResponder class]);
  }
  // pb [TEXT]: sets the run's pasteboard to TEXT, or answers what it holds.
  if ([cmd isEqualToString:@"pb"]) {
    if (a.count) {
      [gBoard clearContents];
      [gBoard setString:[a componentsJoinedByString:@" "] forType:NSPasteboardTypeString];
    }
    return [gBoard stringForType:NSPasteboardTypeString] ?: @"";
  }
  // pb-types: the kinds of what it holds.
  if ([cmd isEqualToString:@"pb-types"]) return [gBoard.types componentsJoinedByString:@" "];
  // pb-picture PATH: a picture is on the clipboard, as one copied in another app
  if ([cmd isEqualToString:@"pb-picture"]) {
    NSBitmapImageRep* rep = [NSBitmapImageRep imageRepWithData:[NSData dataWithContentsOfFile:[a componentsJoinedByString:@" "]]];
    if (!rep) { *err = @"no picture there"; return nil; }
    [gBoard clearContents];
    [gBoard setData:[rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}] forType:NSPasteboardTypePNG];
    return @"";
  }
  // in-hand: the file that was dragged out of our screens, "" when none is.
  if ([cmd isEqualToString:@"in-hand"]) return gFile ? [NSURL URLFromPasteboard:gFile.draggingPasteboard].path ?: @"" : @"";
  // carry X Y PATH: a file from the Finder is held over that point, and stays in the hand; with no PATH the one that was
  // dragged out of our screens. let-go drops it there. The view
  // under the point is told, the first upward that takes any drag, as macOS does.
  if ([cmd isEqualToString:@"carry"]) {
    if (a.count < (gFile ? 2 : 3)) { *err = @"carry X Y PATH, or a link's address"; return nil; }
    NSString* path = a.count > 2 ? [[a subarrayWithRange:NSMakeRange(2, a.count - 2)] componentsJoinedByString:@" "] : [NSURL URLFromPasteboard:gFile.draggingPasteboard].path;
    BOOL link = [path hasPrefix:@"http"];
    if (!link && ![NSFileManager.defaultManager fileExistsAtPath:path]) { *err = [@"no file " stringByAppendingString:path]; return nil; }
    NSPoint p = WinPt(v, a[0].doubleValue, a[1].doubleValue);
    NSView* root = v.window.contentView.superview;
    NSView* to = [root hitTest:[root convertPoint:p fromView:nil]];
    while (to && !to.registeredDraggedTypes.count) to = to.superview;
    // The strip that hears of links lies over the window and takes no press, so no hit finds it (edge.m).
    if (link) for (NSView* one in v.subviews) if (!one.hidden && [one.registeredDraggedTypes containsObject:NSPasteboardTypeURL] && NSPointInRect([one convertPoint:p fromView:nil], one.bounds)) to = one;
    if (!to) { *err = @"nothing there takes a file"; return nil; }
    if (gOver && gOver != to) [gOver draggingExited:gFile];
    BOOL there = gOver == to;
    if (!gFile) gFile = [Drop new], gFile.draggingPasteboard = [NSPasteboard pasteboardWithUniqueName];
    [gFile.draggingPasteboard clearContents];
    [gFile.draggingPasteboard writeObjects:@[ link ? [NSURL URLWithString:path] : [NSURL fileURLWithPath:path] ]];
    gFile.draggingLocation = p, gFile.draggingDestinationWindow = v.window;
    gCursorAt = NSMakePoint(p.x, v.window.frame.size.height - p.y);
    if (!gHeldFile) HoldPicture([NSWorkspace.sharedWorkspace iconForFile:path]);
    gOver = (id)to;
    gTakes = there ? [gOver draggingUpdated:gFile] : [gOver draggingEntered:gFile];
    return [NSString stringWithFormat:@"%@ %@", gTakes ? @"taken" : @"refused", NSStringFromClass(to.class)];
  }
  if ([cmd isEqualToString:@"let-go"]) {
    if (!gOver) { *err = @"no file is in the hand"; return nil; }
    NSView<NSDraggingDestination>* to = gOver;
    gOver = nil;
    BOOL took = gTakes && [to performDragOperation:gFile];
    if (!gTakes) [to draggingExited:gFile];
    [gSource draggingSession:(id _Nonnull)nil endedAtPoint:NSZeroPoint operation:took ? NSDragOperationCopy : NSDragOperationNone];
    gSource = nil;
    [gFile.draggingPasteboard releaseGlobally];
    gFile = nil;
    HoldPicture(nil);
    return took ? @"dropped" : @"refused";
  }
  // key <mods|-> <char> [keycode]
  if ([cmd isEqualToString:@"key"]) {
    NSString* c = a[1];
    unsigned short code = a.count > 2 ? (unsigned short)a[2].intValue : CodeFor(c);
    if ([c isEqualToString:@"esc"]) c = @"\x1b", code = 53;
    else if ([c isEqualToString:@"enter"]) c = @"\r", code = 36;
    else if ([c isEqualToString:@"tab"]) c = @"\t", code = 48;
    else if ([c isEqualToString:@"space"]) c = @" ", code = 49;
    else if ([c isEqualToString:@"left"]) c = @"\uf702", code = 123;
    else if ([c isEqualToString:@"right"]) c = @"\uf703", code = 124;
    else if ([c isEqualToString:@"up"]) c = @"\uf700", code = 126;
    else if ([c isEqualToString:@"down"]) c = @"\uf701", code = 125;
    if (code == NO_KEY) { *err = [@"no key for " stringByAppendingString:c]; return nil; }
    if (gPanel && code == 53) { AnswerPanel(nil); return @"the panel is cancelled"; }
    Key(v, [a[0] isEqualToString:@"-"] ? 0 : ParseMods(a[0]), c, code);
    return NSStringFromClass([v.window.firstResponder class]);
  }
  if ([cmd isEqualToString:@"erase"]) {  // erase N: N backspaces, as the input system delivers them
    id fr = v.window.firstResponder;
    for (int i = 0; i < a[0].intValue; i++) [fr doCommandBySelector:@selector(deleteBackward:)], Frame(v);
    return NSStringFromClass([fr class]);
  }
  // burst <mods> <char> <text>: a shortcut, the text and Enter, all in one turn of the main
  // thread, as keys a person pressed while the app was busy arrive: no frame of the drive's between.
  // Routed as `key` routes them.
  if ([cmd isEqualToString:@"burst"]) {
    NSString* c = a[1];
    unsigned short code = CodeFor(c);
    if (code == NO_KEY) { *err = [@"no key for " stringByAppendingString:c]; return nil; }
    Key(v, ParseMods(a[0]), c, code);
    TypeAll(v, a[2], nil);
    Key(v, 0, @"\r", 36);
    return NSStringFromClass([v.window.firstResponder class]);
  }
  if ([cmd isEqualToString:@"type"]) {
    TypeAll(v, [a componentsJoinedByString:@" "], ^{ Frame(v); });
    return NSStringFromClass([v.window.firstResponder class]);
  }
  // compose STAGE… LAST: a letter made of several keys, as the input system gives it to the field: each stage is shown in it,
  // underlined, and LAST takes their place. `compose ´ é` is a dead key and its letter, `compose k か かん 漢` a word in Japanese.
  if ([cmd isEqualToString:@"compose"]) {
    id<NSTextInputClient> fr = (id)v.window.firstResponder;
    if (a.count < 2 || ![(id)fr conformsToProtocol:@protocol(NSTextInputClient)]) { *err = @"no text field holds the keys"; return nil; }
    for (NSString* stage in [a subarrayWithRange:NSMakeRange(0, a.count - 1)]) {
      [fr setMarkedText:stage selectedRange:NSMakeRange(stage.length, 0) replacementRange:NSMakeRange(NSNotFound, 0)];
      Frame(v);
    }
    [fr insertText:a.lastObject replacementRange:NSMakeRange(NSNotFound, 0)];
    Frame(v);
    return NSStringFromClass([(id)fr class]);
  }
  // paste TEXT: the whole text arrives at once, as a paste delivers it (one insertText; `\n` in
  // TEXT is a line break). The clipboard is never touched.
  if ([cmd isEqualToString:@"paste"]) {
    NSString* text = [[a componentsJoinedByString:@" "] stringByReplacingOccurrencesOfString:@"\\n" withString:@"\n"];
    id fr = v.window.firstResponder;
    if (![fr respondsToSelector:@selector(insertText:replacementRange:)]) { *err = @"no text field holds the keys"; return nil; }
    [fr insertText:text replacementRange:NSMakeRange(NSNotFound, 0)];
    Frame(v);
    return [NSString stringWithFormat:@"%lu chars", (unsigned long)text.length];
  }
  if ([cmd isEqualToString:@"front"]) return [NSString stringWithFormat:@"%@, asked for %d times", WaysToFront(), gFrontAsked];  // front.h
  if ([cmd isEqualToString:@"sound"]) return Sound();  // how many films play, how many the app gave their sound, how many are heard: none ever is
  if ([cmd isEqualToString:@"shot"]) {  // shot PATH [2x]
    // The window server takes the frames of a window off every display one by one, one for each picture. The host has three
    // at most on their way (maximumDrawableCount), and draws no newer one until there is room: these make it, so the picture kept is the newest (#2869).
    for (int older = 0; older < 5; older++) {
      CGImageRef old = CaptureAt(v.window, NO);
      if (old) CGImageRelease(old);
      Frame(v);
      [CATransaction flush];
      usleep(17 * 1000);
    }
    BOOL sharp = a.count > 1 && [a[1] isEqualToString:@"2x"];
    double until = CACurrentMediaTime() + 2.0;
    CGImageRef img = NULL;
    NSString* why = @"the window capture stayed blank (the window has not drawn)";
    for (;;) {
      img = CaptureAt(v.window, sharp);
      if (img && !ImageIsBlank(img)) break;
      if (img) { CGImageRelease(img); img = NULL; }
      else { why = @"the window server returned no image for the window"; }
      if (CACurrentMediaTime() >= until) { *err = why; return nil; }
      Frame(v);
      [CATransaction flush];
      usleep(17 * 1000);
    }
    img = WithPointer(img, gCapMinX, gCapMinY, gCapSx);
    BOOL ok = WritePng(img, a[0]);
    if (img) CGImageRelease(img);
    if (!ok) {
      [[NSFileManager defaultManager] removeItemAtPath:a[0] error:NULL];
      *err = [@"could not write the picture " stringByAppendingString:a[0]];
      return nil;
    }
    return a[0];
  }
  if ([cmd isEqualToString:@"frames"]) {
    Frames(v, a[0].intValue, a[1].intValue, a[2], a[3]);
    return @"started";
  }
  if ([cmd isEqualToString:@"frames-open"]) {
    FramesOpen(v, a[0].intValue, a[1], a[2], a.count > 3 && [a[3] isEqualToString:@"2x"]);
    return @"started";
  }
  if ([cmd isEqualToString:@"ocr"]) return Ocr(v, CGRectMake(a[0].doubleValue, a[1].doubleValue, a[2].doubleValue, a[3].doubleValue));
  if ([cmd isEqualToString:@"ocrfile"]) return OcrFile(a[0], a.count > 4 ? CGRectMake(a[1].doubleValue, a[2].doubleValue, a[3].doubleValue, a[4].doubleValue) : CGRectZero);
  *err = [@"unknown command " stringByAppendingString:cmd];
  return nil;
}

// ---- waiting in the app ------------------------------------------------------------------------
// A condition checked on the main queue every few ms (between the host's frames, which the 60 Hz
// tick above runs), answered the moment it holds or at the timeout: a flow's wait is one round trip.

static void Until(double timeout, BOOL (^cond)(void), void (^done)(BOOL ok, double ms)) {
  double t0 = CACurrentMediaTime();
  BOOL now = NO;
  @try { now = cond(); } @catch (NSException* e) { now = NO; }
  if (now) { done(YES, 0); return; }
  dispatch_source_t t = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
  dispatch_source_set_timer(t, dispatch_time(DISPATCH_TIME_NOW, 4 * NSEC_PER_MSEC), 4 * NSEC_PER_MSEC, NSEC_PER_MSEC);
  __block dispatch_source_t keep = t;  // released when it ends (the handler drops it)
  dispatch_source_set_event_handler(t, ^{
    if (!keep) return;
    BOOL ok = NO;
    @try { ok = cond(); } @catch (NSException* e) { ok = NO; }
    double el = CACurrentMediaTime() - t0;
    if (ok || el >= timeout) {
      dispatch_source_cancel(keep);
      keep = nil;
      done(ok, el * 1000);
    }
  });
  dispatch_resume(t);
}

// Answers once the host has run `frames` more frames (its 60 Hz tick): an input's effects (focus,
// a sheet closing, a hub call it starts) are then in the app's state and on screen, as the next
// thing a person does always comes at least a frame later.
static void AfterFrames(unsigned long frames, void (^then)(void)) {
  unsigned long t0 = Ticks();
  Until(0.5, ^{ return (BOOL)(Ticks() >= t0 + frames); }, ^(BOOL ok, double ms) { then(); });
}

// A condition held over `frames` frames: true at some frame and still true `frames` later, so what
// it names is drawn and on screen (a capture lags the frame that drew it), not only laid out.
static BOOL (^Held(BOOL (^cond)(void), unsigned long frames))(void) {
  __block unsigned long since = ULONG_MAX;
  return ^{
    if (!cond()) { since = ULONG_MAX; return NO; }
    unsigned long t = Ticks();
    if (since == ULONG_MAX) since = t;
    return (BOOL)(t >= since + frames);
  };
}

static BOOL HasKey(NSString* key) {
  NSView* v = Rune();
  void* host = HostOf(v);
  float r[4];
  return v && host && gRect && gRect(host, key.UTF8String, r);
}

static NSString* RectOf(NSString* key) {
  NSView* v = Rune();
  void* host = HostOf(v);
  float r[4];
  if (!(v && host && gRect && gRect(host, key.UTF8String, r))) return nil;
  return [NSString stringWithFormat:@"%.1f %.1f %.1f %.1f", r[0], r[1], r[2], r[3]];
}

// The window's own pixels at 1x (no child windows), for settle.
static NSData* Pixels(void) {
  NSView* v = Rune();
  if (!v || !gCapture) return nil;
  CGImageRef img = gCapture(CGRectNull, 1 << 3, (uint32_t)v.window.windowNumber, (1 << 0) | (1 << 4));
  if (!img) return nil;
  CFDataRef d = CGDataProviderCopyData(CGImageGetDataProvider(img));
  CGImageRelease(img);
  return (__bridge_transfer NSData*)d;
}

static NSData* gMark;  // the window's pixels at the last `mark`

// ---- how long until it shows ---------------------------------------------------------------------
// A part of the window (points, from the top left) is read over and over beside the main thread, each reading kept as its time
// and a sum of its pixels. The caret only goes between pictures that were there before, so a key shows with the first picture
// that was not there in the 1.2 s before it (ADEMark's rule, TESTS.md A8). The window server hands the frames of a window off
// every display out one by one (see `shot`), so a time is a few readings too long and never too short.
typedef struct { double at; uint64_t sum; } Reading;
static NSMutableData* gReadings;
static _Atomic BOOL gReading;
static void Read(CGRect part, void (^started)(void)) {
  uint32_t window = (uint32_t)Rune().window.windowNumber;
  gReadings = [NSMutableData data];
  gReading = YES;
  dispatch_queue_t q = dispatch_queue_create("drive.read", dispatch_queue_attr_make_with_qos_class(NULL, QOS_CLASS_USER_INITIATED, 0));
  dispatch_async(q, ^{
    while (gReading) @autoreleasepool {
      CGImageRef img = gCapture(CGRectNull, 1 << 3, window, (1 << 0) | (1 << 4));
      double at = CACurrentMediaTime();
      if (!img) continue;
      CFDataRef d = CGDataProviderCopyData(CGImageGetDataProvider(img));
      size_t row = CGImageGetBytesPerRow(img), w = CGImageGetWidth(img), h = CGImageGetHeight(img);
      size_t x0 = MIN(w, (size_t)part.origin.x), x1 = MIN(w, (size_t)CGRectGetMaxX(part)), y1 = MIN(h, (size_t)CGRectGetMaxY(part));
      uint64_t sum = 14695981039346656037u;
      for (size_t y = (size_t)part.origin.y; y < y1; y++) {
        const uint32_t* px = (const uint32_t*)(CFDataGetBytePtr(d) + y * row);
        for (size_t x = x0; x < x1; x++) sum = (sum ^ px[x]) * 1099511628211u;
      }
      CFRelease(d);
      CGImageRelease(img);
      Reading one = {at, sum};
      dispatch_sync(dispatch_get_main_queue(), ^{ [gReadings appendBytes:&one length:sizeof one]; });
    }
  });
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1.2 * NSEC_PER_SEC)), dispatch_get_main_queue(), started);
}
// The first reading after `t` that was not there in the 1.2 s before it; -1 when there is none.
static double Shown(double t) {
  const Reading* all = gReadings.bytes;
  size_t n = gReadings.length / sizeof(Reading);
  for (size_t i = 0; i < n; i++) {
    if (all[i].at <= t) continue;
    BOOL old = NO;
    for (size_t k = 0; k < i && !old; k++) old = all[k].at > t - 1.2 && all[k].at <= t && all[k].sum == all[i].sum;
    if (!old) return all[i].at;
  }
  return -1;
}
static BOOL Part(NSArray<NSString*>* a, CGRect* part) {
  if (a.count < 4 || !gCapture) return NO;
  *part = CGRectMake(a[0].doubleValue, a[1].doubleValue, a[2].doubleValue, a[3].doubleValue);
  return !CGRectIsEmpty(*part);
}
// timed X Y W H STILL_MS MAX_MS COMMAND...: does the command, and answers "FIRST SETTLED READINGS | CHANGE ...": ms until that part of
// the window first shows something new, and until the last change before it held still for STILL_MS, -1 for what never came; then each change.
static void Timed(NSArray<NSString*>* a, void (^reply)(NSString*)) {
  CGRect part;
  if (!Part(a, &part) || a.count < 7) { reply(@"err usage: timed X Y W H STILL_MS MAX_MS COMMAND..."); return; }
  double still = a[4].doubleValue / 1000, most = a[5].doubleValue / 1000;
  NSArray* what = [a subarrayWithRange:NSMakeRange(7, a.count - 7)];
  Read(part, ^{
    double t = CACurrentMediaTime();
    NSString* err = nil;
    @try { Run(a[6], what, &err); } @catch (NSException* e) { err = e.reason; }
    if (err) { gReading = NO; reply([@"err " stringByAppendingString:err]); return; }
    __block double first = -1, settled = -1;
    Until(most, ^{
      if (first < 0) first = Shown(t);
      if (first < 0) return NO;
      const Reading* all = gReadings.bytes;
      size_t n = gReadings.length / sizeof(Reading), i = n - 1;
      while (i > 0 && all[i - 1].sum == all[n - 1].sum) i--;
      if (all[n - 1].at - all[i].at < still) return NO;
      settled = all[i].at;
      return YES;
    }, ^(BOOL ok, double ms) {
      gReading = NO;
      const Reading* all = gReadings.bytes;
      size_t n = gReadings.length / sizeof(Reading);
      NSMutableString* changes = [NSMutableString string];
      for (size_t i = 1; i < n; i++) if (all[i].at > t && all[i].sum != all[i - 1].sum) [changes appendFormat:@" %.0f", (all[i].at - t) * 1000];
      reply([NSString stringWithFormat:@"ok %.1f %.1f %lu |%@", first < 0 ? -1 : (first - t) * 1000, settled < 0 ? -1 : (settled - t) * 1000, (unsigned long)n, changes]);
    });
  });
}
// typing X Y W H GAP_MS TEXT: presses each letter's key, GAP_MS apart give or take a fifth, and answers for each the ms until that
// part of the window showed it: "MS ... | READINGS", -1 for one that never showed within 2 s.
static void Typing(NSArray<NSString*>* a, void (^reply)(NSString*)) {
  CGRect part;
  if (!Part(a, &part) || a.count < 6) { reply(@"err usage: typing X Y W H GAP_MS TEXT"); return; }
  double gap = a[4].doubleValue / 1000;
  NSString* text = a[5];
  NSMutableArray<NSNumber*>* at = [NSMutableArray array];
  Read(part, ^{
    __block void (^step)(void);
    step = ^{
      NSUInteger i = at.count;
      if (i == text.length) {
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
          gReading = NO;
          NSMutableArray* out = [NSMutableArray array];
          for (NSNumber* t in at) {
            double seen = Shown(t.doubleValue);
            [out addObject:seen < 0 || seen - t.doubleValue > 2 ? @"-1" : [NSString stringWithFormat:@"%.1f", (seen - t.doubleValue) * 1000]];
          }
          reply([NSString stringWithFormat:@"ok %@ | %lu", [out componentsJoinedByString:@" "], (unsigned long)(gReadings.length / sizeof(Reading))]);
        });
        step = nil;
        return;
      }
      double due = CACurrentMediaTime();
      [at addObject:@(due)];
      TypeOne(Rune(), [text substringWithRange:NSMakeRange(i, 1)]);
      double wait = gap * (0.8 + 0.4 * arc4random_uniform(1000) / 1000.0);
      dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(wait * NSEC_PER_SEC)), dispatch_get_main_queue(), step);
    };
    step();
  });
}

// ---- what a person sees, as text (`./dev qa`) ------------------------------------------------------
// see                      one JSON line: {"screen": rs_see's answer, "menu": [the open menu's items],
//                          "windows": [the bubbles and prompts Chromium shows over the window],
//                          "pointer": the one a person would see}
// rest QUIET NONE MAX      answers the same line once it held still for QUIET ms after a change from
//                          the last `see`, or after NONE ms when nothing changed, at most MAX ms on

static NSString* gSeen;  // the last `see`

static NSString* See(void) {
  NSView* v = Rune();
  void* host = HostOf(v);
  if (!host || !gSee) return nil;
  unsigned long need = gSee(host, NULL, 0);
  NSMutableData* buf = [NSMutableData dataWithLength:need + 1];
  gSee(host, buf.mutableBytes, need + 1);
  [buf setLength:need];
  NSMutableArray* menu = [NSMutableArray array];
  for (NSMenuItem* it in gOpenMenu.itemArray) if (!it.isSeparatorItem && !it.hidden) [menu addObject:it.enabled ? it.title : [it.title stringByAppendingString:@" (disabled)"]];
  NSMutableArray* windows = [NSMutableArray array];
  for (NSWindow* w in v.window.childWindows)
    if (w.isVisible && w.alphaValue > 0.01 && w.frame.size.width > 1 && w.frame.size.height > 1) [windows addObject:w.title.length ? w.title : NSStringFromClass(w.class)];
  NSData* more = [NSJSONSerialization dataWithJSONObject:@{@"menu" : menu, @"windows" : windows, @"pointer" : CursorName(gCursor)} options:0 error:nil];
  NSString* rest = [[NSString alloc] initWithData:more encoding:NSUTF8StringEncoding];
  return [NSString stringWithFormat:@"{\"screen\":%@,%@", [[NSString alloc] initWithData:buf encoding:NSUTF8StringEncoding], [rest substringFromIndex:1]];
}

static void Rest(double quiet, double none, double max, void (^reply)(NSString*)) {
  NSString* before = gSeen;
  __block NSString* last = See();
  __block unsigned long tick = Ticks();
  __block double since = CACurrentMediaTime();
  Until(max / 1000.0, ^{
    unsigned long t = Ticks();
    if (t == tick) return NO;
    tick = t;
    NSString* now = See();
    double at = CACurrentMediaTime();
    if (![now isEqualToString:last]) last = now, since = at;
    return (BOOL)((at - since) * 1000.0 >= ([last isEqualToString:before] ? none : quiet));
  }, ^(BOOL ok, double ms) {
    gSeen = last;
    reply(last ? [NSString stringWithFormat:@"ok %@ %@", ok ? @"still" : @"moving", last] : @"err no screen to see (rebuild the app)");
  });
}

// Runs one command and calls reply exactly once with "ok <result>" or "err <why>": at once for
// most, later for the waits.
//   wait SECS has|hasnt KEY      the key is drawn / not drawn (held over 2 frames, so on screen)
//   (an input command — move, click, key, type, drag... — answers 2 host frames after it ran:
//   code's Stop, moved to and clicked within a millisecond of appearing, was lost)
//   wait SECS state TEXT...      the host's state line contains TEXT
//   hclick <key | x y> [mods]    hover_click: the pointer moves there and rests until the key's
//                                rect and the window's pixels hold still for 2 frames (at most
//                                0.35 s, the old fixed rest), then presses, holds the press
//                                across at least one host frame, and releases: a tap spans
//                                frames, and a press released within one frame never becomes
//                                the drag phases a board's tap is read from
//   mark                         keeps the window's pixels now, for settle's `changed`
//   settle MAXSECS [FRAMES [changed]]  returns once the window's pixels are the same for FRAMES
//                                (3) frames in a row (with `changed`: after first differing from
//                                the last mark), or at MAXSECS (always ok: "ok <ms> settled|moving")
//   frames-wait                  the running `frames` capture has written its pictures
//   frames-open MS DIR PREFIX [2x]  capture until frames-stop (an owner-watched recording runs
//                                however long its action does, then settles plus a 600 ms tail)
//   frames-stop                  end the open capture once written; answers with the last
//                                input's ms since the capture started (check.py `record`)
// One scroll-wheel event at (x, y), the way `wheel` sends it (precise when `precise`: a
// trackpad's points, else a notched wheel's lines).
static void WheelAt(NSView* v, double x, double y, double dy, NSEventModifierFlags mods, BOOL precise) {
  NSPoint wp = WinPt(v, x, y);
  NSView* hitv = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:wp fromView:nil]];
  if (!hitv) hitv = v;
  Mouse(v, NSEventTypeMouseMoved, x, y, mods);
  NSEvent* e = WheelEvent(wp, dy, mods, precise);
  if (e && [hitv respondsToSelector:@selector(scrollWheel:)]) [hitv scrollWheel:e];
  if (mods) Mouse(v, NSEventTypeMouseMoved, x, y, 0);
}

// gesture X Y DY N [mods]: one continuous gesture, as a trackpad sends it: N scroll steps of DY
// pixels, one every 8.33 ms (120 Hz) on the app's own clock, with no round trip between them,
// so the board never rests mid-gesture (a `wheel` per round trip leaves gaps a person's
// gesture never has). Answers once the last step was sent and two host frames ran.
static void Gesture(NSArray<NSString*>* a, void (^reply)(NSString*)) {
  NSView* v = Rune();
  if (!v || a.count < 4) { reply(@"err usage: gesture X Y DY N [mods]"); return; }
  double x = a[0].doubleValue, y = a[1].doubleValue, dy = a[2].doubleValue;
  long n = a[3].integerValue;
  NSEventModifierFlags mods = a.count > 4 ? ParseMods(a[4]) : 0;
  __block long sent = 0;
  __block void (^step)(void);
  __block void (^keep)(void);
  step = ^{
    NSView* rv = Rune();
    if (!rv) { reply(@"err no rune view"); return; }
    WheelAt(rv, x, y, dy, mods, YES);
    Frame(rv);
    sent++;
    if (sent < n) {
      dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1e9 / 120.0)), dispatch_get_main_queue(), keep);
    } else {
      gPointer = NSMakePoint(x, y);
      gLastInputAt = CACurrentMediaTime();
      AfterFrames(2, ^{ reply([NSString stringWithFormat:@"ok %ld steps", sent]); });
      keep = nil;
    }
  };
  keep = step;
  step();
}

// hand X1 Y1 X2 Y2 N [HOLD_MS] [X3 Y3 M]: a drag as a hand makes it, for filming motion: press,
// N dragged events to the second point one every 8.33 ms (120 Hz) on the app's own clock, then
// (given) M more to the third point; held HOLD_MS, released. Unlike `drag`, it forces no host
// frame: the app's own display ticks draw whatever the events did, so a trace of its frames is
// what a person would have seen. Answers once released and two host frames ran.
static void Hand(NSArray<NSString*>* a, void (^reply)(NSString*)) {
  NSView* v = Rune();
  if (!v || a.count < 5) { reply(@"err usage: hand X1 Y1 X2 Y2 N [HOLD_MS] [X3 Y3 M]"); return; }
  double x1 = a[0].doubleValue, y1 = a[1].doubleValue, x2 = a[2].doubleValue, y2 = a[3].doubleValue;
  long n = MAX(1, a[4].integerValue);
  double hold = a.count > 5 ? a[5].doubleValue : 120;
  BOOL leg2 = a.count > 8;
  double x3 = leg2 ? a[6].doubleValue : x2, y3 = leg2 ? a[7].doubleValue : y2;
  long m = leg2 ? MAX(1, a[8].integerValue) : 0;
  Mouse(v, NSEventTypeMouseMoved, x1, y1, 0);
  Mouse(v, NSEventTypeLeftMouseDown, x1, y1, 0);
  __block long i = 0;
  __block void (^step)(void);
  __block void (^keep)(void);
  step = ^{
    NSView* rv = Rune();
    if (!rv) { reply(@"err no rune view"); keep = nil; return; }
    i++;
    double px, py;
    if (i <= n) px = x1 + (x2 - x1) * i / (double)n, py = y1 + (y2 - y1) * i / (double)n;
    else px = x2 + (x3 - x2) * (i - n) / (double)m, py = y2 + (y3 - y2) * (i - n) / (double)m;
    Mouse(rv, NSEventTypeLeftMouseDragged, px, py, 0);
    gPointer = NSMakePoint(px, py);
    if (i < n + m) {
      dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1e9 / 120.0)), dispatch_get_main_queue(), keep);
      return;
    }
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(hold * 1e6)), dispatch_get_main_queue(), ^{
      NSView* uv = Rune();
      if (uv) Mouse(uv, NSEventTypeLeftMouseUp, px, py, 0);
      gLastInputAt = CACurrentMediaTime();
      AfterFrames(2, ^{ reply([NSString stringWithFormat:@"ok %ld steps", i]); });
    });
    keep = nil;
  };
  keep = step;
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(1e9 / 60.0)), dispatch_get_main_queue(), keep);
}

// beats N KIND [X Y A]     what each of N frames costs, one every 8.33 ms as a 120 Hz display asks for them, with one thing a person does
//                          in each: `wheel` A points, `move` A points to the right and back, `type` a letter every 8th, `click` once, `none`. Answers, for each
//                          frame that was drawn, the processor time of the main thread since the one before it, in microseconds (all that the
//                          event, Chromium and the window took), then after `|` how long the window's own step was on the clock.
static IMP gStepWas;
static NSMutableArray<NSNumber*>* gSteps;
static uint64_t ThreadNow(void) { return clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID); }
static void DStep(id self, SEL sel) {
  double from = CACurrentMediaTime();
  ((void (*)(id, SEL))gStepWas)(self, sel);
  if (gSteps) [gSteps addObject:@((CACurrentMediaTime() - from) * 1e6)];
}
static void Beats(NSArray<NSString*>* a, void (^reply)(NSString*)) {
  NSView* v = Rune();
  if (!v || a.count < 2) { reply(@"err usage: beats N wheel|move|type|click|none [X Y A]"); return; }
  Class ours = NSClassFromString(@"IntraView");
  if (!gStepWas) gStepWas = method_setImplementation(class_getInstanceMethod(ours, sel_registerName("step")), (IMP)DStep);
  long n = a[0].integerValue;
  NSString* kind = a[1];
  double x = a.count > 2 ? a[2].doubleValue : 0, y = a.count > 3 ? a[3].doubleValue : 0, by = a.count > 4 ? a[4].doubleValue : 0;
  NSMutableArray<NSNumber*>* costs = [NSMutableArray array];
  gSteps = [NSMutableArray array];
  __block long i = 0;
  __block uint64_t was = ThreadNow();
  __block NSUInteger drawn = 0;
  dispatch_source_t beat = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
  dispatch_source_set_timer(beat, DISPATCH_TIME_NOW, NSEC_PER_SEC / 120, NSEC_PER_MSEC / 4);
  dispatch_source_set_event_handler(beat, ^{
    uint64_t now = ThreadNow();
    if (i > 0 && gSteps.count > drawn) [costs addObject:@((now - was) / 1000)];
    drawn = gSteps.count;
    was = now;
    if (i++ >= n) {
      dispatch_source_cancel(beat);
      NSString* said = [NSString stringWithFormat:@"ok %@ | %@", [costs componentsJoinedByString:@" "], [gSteps componentsJoinedByString:@" "]];
      gSteps = nil;
      gLastInputAt = CACurrentMediaTime();
      reply(said);
      return;
    }
    if ([kind isEqualToString:@"wheel"]) {
      NSEvent* e = WheelEvent(WinPt(v, x, y), by, 0, YES);
      NSView* to = [v.window.contentView.superview hitTest:[v.window.contentView.superview convertPoint:WinPt(v, x, y) fromView:nil]] ?: v;
      if (i == 1) Mouse(v, NSEventTypeMouseMoved, x, y, 0);
      [to scrollWheel:e];
    } else if ([kind isEqualToString:@"move"]) {
      long at = i % 120;
      Mouse(v, NSEventTypeMouseMoved, x + by * (at < 60 ? at : 120 - at) / 60.0, y + 2 * (at < 60 ? at : 120 - at), 0);
    } else if ([kind isEqualToString:@"click"]) {
      if (i == 2) Mouse(v, NSEventTypeLeftMouseDown, x, y, 0);
      if (i == 4) Mouse(v, NSEventTypeLeftMouseUp, x, y, 0);
    } else if ([kind isEqualToString:@"type"] && i % 8 == 1) TypeOne(v, i % 48 == 41 ? @" " : @"a");
  });
  dispatch_resume(beat);
}

static void Exec(NSString* cmd, NSArray<NSString*>* args, void (^reply)(NSString*)) {
  if ([cmd isEqualToString:@"beats"]) { Beats(args, reply); return; }
  if ([cmd isEqualToString:@"hand"]) {
    Hand(args, reply);
    return;
  }
  if ([cmd isEqualToString:@"gesture"]) {
    Gesture(args, reply);
    return;
  }
  if ([cmd isEqualToString:@"frames-wait"]) {
    dispatch_group_t g = gFrames;
    dispatch_group_t og = gOpenFrames;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
      if (g) dispatch_group_wait(g, DISPATCH_TIME_FOREVER);
      if (og) dispatch_group_wait(og, DISPATCH_TIME_FOREVER);
      NSString* why = FramesError();
      dispatch_async(dispatch_get_main_queue(), ^{ reply(why.length ? [@"err " stringByAppendingString:why] : @"ok done"); });
    });
    return;
  }
  if ([cmd isEqualToString:@"frames-stop"]) {
    gFramesStop = 1;
    dispatch_group_t g = gOpenFrames;
    double t0 = gFramesT0;
    double inp = gLastInputAt;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
      if (g) dispatch_group_wait(g, DISPATCH_TIME_FOREVER);
      double ms = inp > 0 ? (inp - t0) * 1000.0 : -1;
      NSString* why = FramesError();
      dispatch_async(dispatch_get_main_queue(), ^{
        reply(why.length ? [@"err " stringByAppendingString:why]
                        : [NSString stringWithFormat:@"ok stopped last-input %.1f", ms]);
      });
    });
    return;
  }
  if ([cmd isEqualToString:@"wait"]) {
    if (args.count < 3) { reply(@"err usage: wait SECS has|hasnt|state ARG"); return; }
    double secs = args[0].doubleValue;
    NSString* kind = args[1];
    NSString* arg = [[args subarrayWithRange:NSMakeRange(2, args.count - 2)] componentsJoinedByString:@" "];
    BOOL (^cond)(void);
    if ([kind isEqualToString:@"has"]) cond = ^{ return HasKey(arg); };
    else if ([kind isEqualToString:@"hasnt"]) cond = ^{ NSView* v = Rune(); return (BOOL)(v && HostOf(v) && gRect && !HasKey(arg)); };
    else if ([kind isEqualToString:@"state"]) cond = ^{
      NSView* v = Rune();
      void* host = HostOf(v);
      if (!host || !gState) return NO;
      char buf[4096];
      gState(host, buf, sizeof buf);
      return (BOOL)(strstr(buf, arg.UTF8String) != NULL);
    };
    else { reply([@"err unknown wait " stringByAppendingString:kind]); return; }
    Until(secs, Held(cond, 2), ^(BOOL ok, double ms) {
      reply(ok ? [NSString stringWithFormat:@"ok %.0f", ms] : [NSString stringWithFormat:@"err timeout after %gs: %@ %@", secs, kind, arg]);
    });
    return;
  }
  if ([cmd isEqualToString:@"hclick"]) {
    NSString* err = nil;
    NSString* moved = nil;
    @try { moved = Run(@"move", args, &err); } @catch (NSException* e) { err = [NSString stringWithFormat:@"exception %@", e.reason]; }
    if (err) { reply([@"err " stringByAppendingString:err]); return; }
    // The key, when the target is one (a trailing modifier word is not).
    NSString* key = nil;
    if (args.count == 1 || (args.count == 2 && [args[1] rangeOfString:@"^(cmd|shift|alt|ctrl)(\\+(cmd|shift|alt|ctrl))*$" options:NSRegularExpressionSearch].location != NSNotFound))
      key = args[0];
    unsigned long t0 = Ticks();
    __block unsigned long last = t0;
    __block NSString* prev = key ? RectOf(key) : nil;
    __block NSData* px0 = Pixels();
    __block int still = 0;
    Until(0.35, ^{
      unsigned long t = Ticks();
      if (t == last) return NO;
      last = t;
      // Still = the target's rect and the window's pixels both unchanged since the last frame:
      // the hover's own reaction and anything else in motion (a sheet closing, a board fitting
      // its camera) have played out, as a hand would wait for them.
      NSString* r = key ? RectOf(key) : nil;
      NSData* px = Pixels();
      BOOL same = (!key || (r && prev && [r isEqualToString:prev])) && px && px0 && [px isEqualToData:px0];
      still = same ? still + 1 : 0;
      prev = r;
      px0 = px;
      return (BOOL)(t - t0 >= 3 && still >= 2);
    }, ^(BOOL ok, double ms) {
      NSString* e2 = nil;
      NSString* res = nil;
      @try { res = Run(@"down", args, &e2); } @catch (NSException* e) { e2 = [NSString stringWithFormat:@"exception %@", e.reason]; }
      if (e2) { reply([@"err " stringByAppendingString:e2]); return; }
      // Hold the press across at least one host frame before releasing (AfterFrames, never a
      // sleep): down and up in one frame read as no tap on a canvas board.
      AfterFrames(1, ^{
        NSString* e3 = nil;
        NSString* res2 = nil;
        @try { res2 = Run(@"up", args, &e3); } @catch (NSException* e) { e3 = [NSString stringWithFormat:@"exception %@", e.reason]; }
        NSString* ans = e3 ? [@"err " stringByAppendingString:e3] : [@"ok " stringByAppendingString:res2 ?: res ?: @""];
        if (!e3) gLastInputAt = CACurrentMediaTime();
        AfterFrames(2, ^{ reply(ans); });
      });
    });
    (void)moved;
    return;
  }
  if ([cmd isEqualToString:@"see"]) {
    gSeen = See();
    reply(gSeen ? [@"ok " stringByAppendingString:gSeen] : @"err no screen to see (rebuild the app)");
    return;
  }
  if ([cmd isEqualToString:@"rest"]) {
    if (args.count < 3) { reply(@"err usage: rest QUIET_MS NONE_MS MAX_MS"); return; }
    Rest(args[0].doubleValue, args[1].doubleValue, args[2].doubleValue, reply);
    return;
  }
  if ([cmd isEqualToString:@"mark"]) {
    gMark = Pixels();
    reply(gMark ? @"ok marked" : @"err no capture");
    return;
  }
  if ([cmd isEqualToString:@"cost"]) { reply([NSString stringWithFormat:@"ok %.3f", (gTurnCost + gEyeCost) / 1e9]); return; }
  if ([cmd isEqualToString:@"timed"]) { Timed(args, reply); return; }
  if ([cmd isEqualToString:@"typing"]) { Typing(args, reply); return; }
  if ([cmd isEqualToString:@"settle"]) {
    double secs = args.count ? args[0].doubleValue : 0.5;
    int need = args.count > 1 ? MAX(1, args[1].intValue) : 3;
    // `changed`: first the pixels must differ from the last `mark` (a change that arrives
    // later, e.g. a theme the hub pushes, is not mistaken for a still window before it).
    __block NSData* mark = (args.count > 2 && [args[2] isEqualToString:@"changed"]) ? gMark : nil;
    __block unsigned long last = Ticks();
    __block NSData* prev = Pixels();
    __block int same = 0;
    Until(secs, ^{
      unsigned long t = Ticks();
      if (t == last) return NO;
      last = t;
      NSData* px = Pixels();
      if (mark) {
        if (!px || [px isEqualToData:mark]) return NO;
        mark = nil;
      }
      same = (px && prev && [px isEqualToData:prev]) ? same + 1 : 0;
      prev = px;
      return (BOOL)(same >= need);
    }, ^(BOOL ok, double ms) { reply([NSString stringWithFormat:@"ok %.0f %@", ms, ok ? @"settled" : @"moving"]); });
    return;
  }
  NSString* err = nil;
  NSString* res = nil;
  @try {
    // A panel lies over the window: what a person does next goes to it.
    if (gPanel && IsInputCmd(cmd) && !([cmd isEqualToString:@"key"] && [args.lastObject isEqualToString:@"esc"]))
      err = [NSString stringWithFormat:@"a panel is up (%@): panel cancel, or panel choose PATH", TellPanel()];
    else
      res = Run(cmd, args, &err);
  } @catch (NSException* e) {
    err = [NSString stringWithFormat:@"exception %@", e.reason];
  }
  NSString* ans = err ? [@"err " stringByAppendingString:err] : [@"ok " stringByAppendingString:res ?: @""];
  if (!err && IsInputCmd(cmd)) { AfterFrames(2, ^{ reply(ans); }); return; }
  reply(ans);
}

static void Split(NSString* line, NSString** rid, NSString** cmd, NSArray** args) {
  NSArray* parts = [line componentsSeparatedByString:@" "];
  *rid = parts[0];
  *cmd = parts.count > 1 ? parts[1] : nil;
  *args = parts.count > 2 ? [parts subarrayWithRange:NSMakeRange(2, parts.count - 2)] : @[];
}

// The file fallback: one line at a time; an answer that comes later holds the next line back.
static void Poll(void) {
  if (gBusy) return;
  NSString* path = [gDir stringByAppendingPathComponent:@"in"];
  NSFileHandle* fh = [NSFileHandle fileHandleForReadingAtPath:path];
  if (!fh) return;
  [fh seekToFileOffset:gInOffset];
  NSData* d = [fh readDataToEndOfFile];
  [fh closeFile];
  const char* bytes = d.bytes;
  NSUInteger start = 0;
  unsigned long long base = gInOffset;
  for (NSUInteger i = 0; i < d.length && !gBusy; i++) {
    if (bytes[i] != '\n') continue;
    NSString* line = [[NSString alloc] initWithBytes:bytes + start length:i - start encoding:NSUTF8StringEncoding];
    start = i + 1;
    gInOffset = base + start;  // consumed: a later line waits for this one's answer
    if (!line.length) continue;
    NSString *rid, *cmd; NSArray* args;
    Split(line, &rid, &cmd, &args);
    if (!cmd) { Out([rid stringByAppendingString:@" err empty"]); continue; }
    gBusy = YES;
    Exec(cmd, args, ^(NSString* ans) { Out([NSString stringWithFormat:@"%@ %@", rid, ans]); gBusy = NO; });
  }
}

// ---- the socket ---------------------------------------------------------------------------------

static void Log(NSString* name, NSString* line) {
  FILE* f = fopen([gDir stringByAppendingPathComponent:name].fileSystemRepresentation, "a");
  if (!f) return;
  fprintf(f, "%s\n", line.UTF8String);
  fclose(f);
}

static void Answer(int fd, NSString* rid, NSString* ans) {
  ans = [ans stringByReplacingOccurrencesOfString:@"\n" withString:@" "];
  Out([NSString stringWithFormat:@"%@ %@", rid, ans.length > 4000 ? [ans substringToIndex:4000] : ans]);
  int fl = fcntl(fd, F_GETFL);
  fcntl(fd, F_SETFL, fl & ~O_NONBLOCK);  // a long answer (ocr, views) is written whole
  NSData* d = [[ans stringByAppendingString:@"\n"] dataUsingEncoding:NSUTF8StringEncoding];
  const char* p = d.bytes;
  size_t n = d.length, off = 0;
  while (off < n) {
    ssize_t w = write(fd, p + off, n - off);
    if (w < 0 && errno == EINTR) continue;
    if (w <= 0) break;  // the client gave up (its timeout): nothing to tell
    off += (size_t)w;
  }
  close(fd);
}

// rpc PORT BASE64: that whole HTTP/1.0 request to the hub, from the app's own process as its window's calls are, and the answer's body.
static NSString* Ask(int port, NSData* said) {
  int s = socket(AF_INET, SOCK_STREAM, 0), one = 1;
  if (s < 0) return @"err no socket";
  fcntl(s, F_SETFD, FD_CLOEXEC);
  setsockopt(s, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof one);
  struct sockaddr_in to = {.sin_len = sizeof to, .sin_family = AF_INET, .sin_port = htons(port), .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
  NSMutableData* all = [NSMutableData data];
  BOOL sent = connect(s, (struct sockaddr*)&to, sizeof to) == 0 && write(s, said.bytes, said.length) == (ssize_t)said.length;
  char part[65536];
  for (ssize_t n; sent && (n = read(s, part, sizeof part)) > 0;) [all appendBytes:part length:(NSUInteger)n];
  close(s);
  NSRange end = [all rangeOfData:[NSData dataWithBytes:"\r\n\r\n" length:4] options:0 range:NSMakeRange(0, all.length)];
  if (end.location == NSNotFound) return @"err the hub did not answer";
  return [[NSString alloc] initWithData:[all subdataWithRange:NSMakeRange(NSMaxRange(end), all.length - NSMaxRange(end))] encoding:NSUTF8StringEncoding] ?: @"err not text";
}

static void Serve(int fd) {
  int one = 1;
  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof one);
  fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK);
  int out = dup(fd);  // answered on its own descriptor: the read source owns (and closes) fd
  dispatch_source_t src = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, (uintptr_t)fd, 0, dispatch_get_main_queue());
  NSMutableData* buf = [NSMutableData data];
  __block dispatch_source_t keep = src;
  __block BOOL replied = NO;
  dispatch_source_set_cancel_handler(src, ^{ close(fd); });
  dispatch_source_set_event_handler(src, ^{
    if (!keep) return;
    char chunk[4096];
    ssize_t n = read(fd, chunk, sizeof chunk);
    if (n > 0) [buf appendBytes:chunk length:(size_t)n];
    if (n < 0 && (errno == EAGAIN || errno == EINTR)) return;
    const char* b = buf.bytes;
    const char* nl = buf.length ? memchr(b, '\n', buf.length) : NULL;
    if (!nl && n > 0) return;
    dispatch_source_cancel(keep);
    keep = nil;
    if (!nl) { if (!replied) close(out); return; }  // closed before a whole line
    replied = YES;
    NSString* line = [[NSString alloc] initWithBytes:b length:(NSUInteger)(nl - b) encoding:NSUTF8StringEncoding] ?: @"";
    Log(@"sock.in", [line containsString:@" rpc "] ? @"rpc" : line);  // its request holds the hub's token
    NSString *rid, *cmd; NSArray* args;
    Split(line, &rid, &cmd, &args);
    if (!cmd) { Answer(out, rid, @"err empty"); return; }
    if ([cmd isEqualToString:@"rpc"] && args.count == 2) {
      dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{ Answer(out, rid, Ask([args[0] intValue], [[NSData alloc] initWithBase64EncodedString:args[1] options:0])); });
      return;
    }
    Exec(cmd, args, ^(NSString* ans) { Answer(out, rid, ans); });
  });
  dispatch_resume(src);
}

static BOOL Listen(void) {
  NSString* path = [gDir stringByAppendingPathComponent:@"d.sock"];
  struct sockaddr_un a = {0};
  a.sun_family = AF_UNIX;
  if (strlen(path.fileSystemRepresentation) >= sizeof a.sun_path) {
    fprintf(stderr, "drive: %s is too long for a socket; using the file protocol\n", path.UTF8String);
    return NO;
  }
  strcpy(a.sun_path, path.fileSystemRepresentation);
  unlink(a.sun_path);
  int s = socket(AF_UNIX, SOCK_STREAM, 0);
  if (s < 0 || bind(s, (struct sockaddr*)&a, sizeof a) != 0 || listen(s, 64) != 0) {
    fprintf(stderr, "drive: cannot listen on %s (%s); using the file protocol\n", a.sun_path, strerror(errno));
    if (s >= 0) close(s);
    return NO;
  }
  fcntl(s, F_SETFL, fcntl(s, F_GETFL) | O_NONBLOCK);
  static dispatch_source_t acc;
  acc = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, (uintptr_t)s, 0, dispatch_get_main_queue());
  dispatch_source_set_event_handler(acc, ^{
    for (;;) {
      int c = accept(s, NULL, NULL);
      if (c < 0) break;
      Serve(c);
    }
  });
  dispatch_resume(acc);
  fprintf(stderr, "drive: listening on %s\n", a.sun_path);
  return YES;
}

// A file put in the Trash goes to a folder of the walk's own: the person's Trash is theirs.
static BOOL DTrash(NSFileManager* self, SEL _cmd, NSURL* file, NSURL** to, NSError** why) {
  NSURL* trash = [NSURL fileURLWithPath:[(NSProcessInfo.processInfo.environment[@"HOME"] ?: NSTemporaryDirectory()) stringByAppendingPathComponent:@".Trash"]];
  if ([trash.path isEqualToString:[NSHomeDirectoryForUser(NSUserName()) stringByAppendingPathComponent:@".Trash"]]) return NO;
  [self createDirectoryAtURL:trash withIntermediateDirectories:YES attributes:nil error:nil];
  NSURL* at = [trash URLByAppendingPathComponent:file.lastPathComponent];
  [self removeItemAtURL:at error:nil];
  if (![self moveItemAtURL:file toURL:at error:why]) return NO;
  if (to) *to = at;
  return YES;
}

static id DGeneralPasteboard(id self, SEL _cmd) { return gBoard; }

// Cocoa ignores HOME, so a page's download would land in the person's own Downloads. Only this folder
// moves: a whole throwaway home empties the text reader's model cache, and `ocr` then hangs the app.
static NSArray<NSString*>* DSearchPath(NSSearchPathDirectory which, NSSearchPathDomainMask domains, BOOL expand) {
  const char* dir = getenv("DRIVE_DIR");
  if (which != NSDownloadsDirectory || !dir) return NSSearchPathForDirectoriesInDomains(which, domains, expand);
  return @[ [@(dir) stringByAppendingPathComponent:@"home/Downloads"] ];
}
// AppKit plays the Mac's alert sound for a key nothing takes. A driven app is told instead of heard: the log names it.
static void DAlertSound(SystemSoundID sound) { fprintf(stderr, "drive: alert sound %u, not played: a key or a command nothing took\n", sound); }
static void DBeep(void) { DAlertSound(kSystemSoundID_UserPreferredAlert); }
// A film of a driven app is never heard: every player is muted before it plays, and stays so. What the app asked for is kept, and
// `sound` tells it.
static NSMapTable<AVPlayer*, NSNumber*>* gLoud;
static void (*gSetMuted)(id, SEL, BOOL);
static void (*gSetRate)(id, SEL, float);
static void (*gPlay)(id, SEL);
static void Hush(AVPlayer* p) {
  if (![gLoud objectForKey:p]) [gLoud setObject:@YES forKey:p];  // a player begins with its sound on
  gSetMuted(p, @selector(setMuted:), YES);
}
static void DSetMuted(AVPlayer* p, SEL _cmd, BOOL muted) {
  [gLoud setObject:@(!muted) forKey:p];
  gSetMuted(p, _cmd, YES);
}
static void DSetRate(AVPlayer* p, SEL _cmd, float rate) { Hush(p); gSetRate(p, _cmd, rate); }
static void DPlay(AVPlayer* p, SEL _cmd) { Hush(p); gPlay(p, _cmd); }
static void HushPlayers(void) {
  gLoud = [NSMapTable weakToStrongObjectsMapTable];
  Class players = AVPlayer.class;
  gSetMuted = (void (*)(id, SEL, BOOL))method_setImplementation(class_getInstanceMethod(players, @selector(setMuted:)), (IMP)DSetMuted);
  gSetRate = (void (*)(id, SEL, float))method_setImplementation(class_getInstanceMethod(players, @selector(setRate:)), (IMP)DSetRate);
  gPlay = (void (*)(id, SEL))method_setImplementation(class_getInstanceMethod(players, @selector(play)), (IMP)DPlay);
}
static NSString* Sound(void) {
  int plays = 0, loud = 0, let = 0;
  for (AVPlayer* p in gLoud.keyEnumerator) {
    if (p.rate == 0) continue;
    plays++;
    if ([gLoud objectForKey:p].boolValue) loud++;
    if (!p.muted) let++;
  }
  return [NSString stringWithFormat:@"%d playing, %d with sound, %d heard", plays, loud, let];
}
__attribute__((used, section("__DATA,__interpose"))) static struct { const void* mine; const void* theirs; } gInterpose[] = {
  {(const void*)DAlertSound, (const void*)AudioServicesPlayAlertSound},
  {(const void*)DAlertSound, (const void*)AudioServicesPlaySystemSound},
  {(const void*)DBeep, (const void*)NSBeep},
  {(const void*)DSearchPath, (const void*)NSSearchPathForDirectoriesInDomains},
  {(const void*)DAlpha, (const void*)CGSSetWindowAlpha},
  {(const void*)DListAlpha, (const void*)CGSSetWindowListAlpha},
  {(const void*)DTransactionAlpha, (const void*)SLSTransactionSetWindowAlpha},
};

__attribute__((constructor)) static void DriveInit(void) {
  // Only the browser process: helpers carry --type=.
  for (int i = 0; i < *_NSGetArgc(); i++) if (strncmp((*_NSGetArgv())[i], "--type=", 7) == 0) return;
  const char* dir = getenv("DRIVE_DIR");
  if (!dir) return;
  unsetenv("DYLD_INSERT_LIBRARIES");  // helpers start clean
  gDir = @(dir);
  HoldFront();
  StayBehind();
  HoldEveryWindow();
  OwnPointer();
  HushPlayers();
  gBoard = [NSPasteboard pasteboardWithUniqueName];
  method_setImplementation(class_getClassMethod(NSEvent.class, @selector(pressedMouseButtons)), (IMP)DPressedMouseButtons);
  gCurrentEvent = method_setImplementation(class_getInstanceMethod(NSApplication.class, @selector(currentEvent)), (IMP)DCurrentEvent);
  method_setImplementation(class_getClassMethod(NSPasteboard.class, @selector(generalPasteboard)), (IMP)DGeneralPasteboard);
  method_setImplementation(class_getInstanceMethod(NSFileManager.class, @selector(trashItemAtURL:resultingItemURL:error:)), (IMP)DTrash);
  gCapture = (CaptureFn)dlsym(RTLD_DEFAULT, "CGWindowListCreateImage");
  fprintf(stderr, "drive: loaded in pid %d, dir %s, capture %d\n", getpid(), dir, gCapture != NULL);
  // Commands run on the main queue (the thread AppKit and the host run on); lookups resolve once
  // the framework is loaded and the Rune view exists. The socket answers at once; the timer
  // resolves the host's lookups and serves the file fallback.
  dispatch_async(dispatch_get_main_queue(), ^{
    NSString* front = WaysToFront();
    fprintf(stderr, "drive: the ways to the front: %s\n", front.UTF8String);
    if (![front hasPrefix:@"all "]) _exit(70);  // before anything is shown: the person would lose the keyboard
    Listen();
  });
  [[NSNotificationCenter defaultCenter] addObserverForName:NSMenuDidBeginTrackingNotification object:nil queue:nil
                                                usingBlock:^(NSNotification* n) { if (![n.object supermenu]) gOpenMenu = n.object; }];
  [[NSNotificationCenter defaultCenter] addObserverForName:NSMenuDidEndTrackingNotification object:nil queue:nil
                                                usingBlock:^(NSNotification* n) { if (n.object == gOpenMenu) gOpenMenu = nil; }];
  static dispatch_source_t timer;
  timer = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
  dispatch_source_set_timer(timer, dispatch_time(DISPATCH_TIME_NOW, 500 * NSEC_PER_MSEC), 30 * NSEC_PER_MSEC, 5 * NSEC_PER_MSEC);
  dispatch_source_set_event_handler(timer, ^{
    static BOOL said;
    if (!said) { said = YES; fprintf(stderr, "drive: polling %s/in\n", gDir.UTF8String); }
    if (!gFind && ResolveSyms()) fprintf(stderr, "drive: host lookups resolved\n");
    Poll();
  });
  dispatch_resume(timer);
}
