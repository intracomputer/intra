// Keeps every window of a test off every display, so that the person never sees one. The one guard: for the plain
// window (window.m), the driver in the real app (ui/host/try/drive.m) and anything that measures a window.
//
// macOS brings a titled window made off every display back onto one before it is shown, and Mission Control shows small
// pictures of the windows of a Space wherever they stand. So a window of a test is in no Space a person can come to: it is
// in one of its own, which is never shown, and nothing in it is drawn on any display. It is off every display besides.
//
// The rule: a window is clear (alpha 0) before it is ordered in and through every move, and it gets its alpha back only
// when the window server says, asked again each time, that it is in our Space, in no other, and on no display. What was so
// before counts for nothing: macOS puts a window back in the person's Space by itself as it comes in again (2026-12-25).
// Behind the rule is a second guard: at every turn of the app, and 100 times a second beside it, the server is asked which
// of our windows it has on a display, and one that is not clear is made clear there and then, and told.
//
// HoldWindows() before the first window is made does this, StayOff() before a window of the test's own is ordered in takes
// it off every display. away_test.m proves both.

#pragma once
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <dlfcn.h>
#import <objc/runtime.h>

static inline BOOL OnAnyScreen(NSRect f) {
  for (NSScreen* s in NSScreen.screens) if (NSIntersectsRect(f, s.frame)) return YES;
  return NO;
}

// AppKit keeps 40 px of a titled window on a display; the test window is let go anywhere.
static inline NSRect DUnconstrained(id self, SEL _cmd, NSRect r, NSScreen* s) { return r; }
static inline void LetGo(NSWindow* w) {
  Class c = object_getClass(w);
  Method m = class_getInstanceMethod(c, @selector(constrainFrameRect:toScreen:));
  if (method_getImplementation(m) != (IMP)DUnconstrained)
    class_replaceMethod(c, @selector(constrainFrameRect:toScreen:), (IMP)DUnconstrained, method_getTypeEncoding(m));
}

// ---- The Space nobody comes to

static int (*gServer)(void);
static uint64_t (*gMakeSpace)(int, int, CFDictionaryRef);
static void (*gJoin)(int, CFArrayRef, CFArrayRef);
static void (*gPart)(int, CFArrayRef, CFArrayRef);
static CFArrayRef (*gSpacesOf)(int, int, CFArrayRef);
static int (*gServerBounds)(int, uint32_t, CGRect*);
static int (*gServerAlpha)(int, uint32_t, float*);
static int (*gServerSetAlpha)(int, uint32_t, float);
static int (*gServerIn)(int, uint32_t, uint8_t*);
static int (*gServerOrder)(int, uint32_t, int, uint32_t);
static int (*gServerShows)(int, int, int, uint32_t*, int*);
static int (*gTags)(int, uint32_t, uint64_t*, int);
static int (*gClearTags)(int, uint32_t, uint64_t*, int);
static uint64_t gUnseen;
static inline void* ServerCall(const char* name) {
  void* f = dlsym(RTLD_DEFAULT, name);
  if (f) return f;
  // Without it a window could be seen, so the run ends here instead.
  fprintf(stderr, "FAIL this macOS has no %s; windows cannot be kept in a Space of their own\n", name);
  _exit(70);
}
static inline void FindServer(void) {
  gServer = ServerCall("CGSMainConnectionID");
  gMakeSpace = ServerCall("CGSSpaceCreate");
  gJoin = ServerCall("CGSAddWindowsToSpaces");
  gPart = ServerCall("CGSRemoveWindowsFromSpaces");
  gSpacesOf = ServerCall("CGSCopySpacesForWindows");
  gServerBounds = ServerCall("CGSGetWindowBounds");
  gServerAlpha = ServerCall("CGSGetWindowAlpha");
  gServerSetAlpha = ServerCall("CGSSetWindowAlpha");
  gServerIn = ServerCall("CGSWindowIsOrderedIn");
  gServerOrder = ServerCall("CGSOrderWindow");
  gServerShows = ServerCall("CGSGetOnScreenWindowList");
  gTags = ServerCall("CGSGetWindowTags");
  gClearTags = ServerCall("CGSClearWindowTags");
}

// Each of these asks the window server, by the window's number, and takes no answer for the worst one.
static inline NSArray* SpacesOf(NSInteger n) {  // every Space it is in, the person's and ours
  return CFBridgingRelease(gSpacesOf(gServer(), 15, (__bridge CFArrayRef)@[ @(n) ]));
}
// The server's own marks on a window that is in every Space, and on one it moves to the Space in front as it comes in.
static const uint64_t kGoesElsewhere = 1ull << 11 | 1ull << 33;
static inline BOOL Kept(NSInteger n) {  // in our Space, in no other, and it stays
  uint64_t tags = kGoesElsewhere;
  if (n <= 0 || !gUnseen || gTags(gServer(), (uint32_t)n, &tags, 64) || (tags & kGoesElsewhere)) return NO;
  NSArray* in = SpacesOf(n);
  return in.count == 1 && [in[0] unsignedLongLongValue] == gUnseen;
}
static inline BOOL OnDisplay(NSInteger n) {
  CGRect at;
  CGDirectDisplayID ids[16];
  uint32_t count = 0;
  if (n <= 0 || gServerBounds(gServer(), (uint32_t)n, &at) || CGGetActiveDisplayList(16, ids, &count)) return YES;
  for (uint32_t i = 0; i < count; i++) if (CGRectIntersectsRect(at, CGDisplayBounds(ids[i]))) return YES;
  return NO;
}
static inline BOOL Unseen(NSInteger n) { return Kept(n) && !OnDisplay(n); }
static inline BOOL OrderedIn(NSInteger n) {
  uint8_t in = 0;
  return n > 0 && !gServerIn(gServer(), (uint32_t)n, &in) && in;
}

static inline void Guard(void);
// Puts it in ours, and out of every other: whether the server then says so. A window macOS has not made yet cannot be put.
static inline BOOL Unsee(NSWindow* w) {
  NSInteger n = w.windowNumber;
  if (n <= 0) return NO;
  if (!gUnseen) gUnseen = gMakeSpace(gServer(), 1, NULL), Guard();
  if (!gUnseen) return NO;
  if (Kept(n)) return YES;
  uint64_t elsewhere = kGoesElsewhere;
  gClearTags(gServer(), (uint32_t)n, &elsewhere, 64);
  CFArrayRef it = (__bridge CFArrayRef)@[ @(n) ];
  gJoin(gServer(), it, (__bridge CFArrayRef)@[ @(gUnseen) ]);
  NSMutableArray* theirs = [NSMutableArray arrayWithArray:SpacesOf(n) ?: @[]];
  [theirs removeObject:@(gUnseen)];
  if (theirs.count) gPart(gServer(), it, (__bridge CFArrayRef)theirs);
  return Kept(n);
}

// The window that was taken off every display, once there is one.
static NSWindow* gOffWin;

// ---- Clear until the server says it is away

static IMP gSetAlpha;
static char gWanted;
static NSHashTable<NSWindow*>* gWaiting;  // clear for now, and asked about again at the next turn
static inline void PutAlpha(NSWindow* w, CGFloat a) { ((void (*)(id, SEL, CGFloat))gSetAlpha)(w, @selector(setAlphaValue:), a); }
// AppKit tells the server a hidden window's alpha only as it orders it in, so the server is told here too.
static inline void Clear(NSWindow* w) {
  if (!objc_getAssociatedObject(w, &gWanted)) objc_setAssociatedObject(w, &gWanted, @(w.alphaValue), OBJC_ASSOCIATION_RETAIN);
  if (w.alphaValue > 0) PutAlpha(w, 0);
  if (w.windowNumber > 0) gServerSetAlpha(gServer(), (uint32_t)w.windowNumber, 0);
}
// A move takes the windows hung on it along, with no call for each.
static inline void ClearAll(NSWindow* w) {
  Clear(w);
  for (NSWindow* child in w.childWindows) ClearAll(child);
}
// AppKit's calls reach the server a little late, so one that has just come in is held for a moment, and one that had to be
// put back for longer: the server may still be about to move it.
static char gHoldUntil;
static const double kComesIn = 0.02, kPutBack = 0.15;
static inline void Settle(NSWindow* w);
static inline void Hold(NSWindow* w, double secs) {
  objc_setAssociatedObject(w, &gHoldUntil, @(CACurrentMediaTime() + secs), OBJC_ASSOCIATION_RETAIN);
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)((secs + 0.002) * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{ Settle(w); });
}
static inline void Settle(NSWindow* w) {
  Clear(w);
  CGFloat want = [objc_getAssociatedObject(w, &gWanted) doubleValue];
  if (!w.visible || want <= 0) return [gWaiting removeObject:w];
  if (!Kept(w.windowNumber)) Unsee(w), Hold(w, kPutBack);
  BOOL held = CACurrentMediaTime() < [objc_getAssociatedObject(w, &gHoldUntil) doubleValue];
  if (held || !Kept(w.windowNumber) || !OrderedIn(w.windowNumber) || OnDisplay(w.windowNumber) || OnAnyScreen(w.frame)) return [gWaiting addObject:w];
  [gWaiting removeObject:w];
  PutAlpha(w, want);
  gServerSetAlpha(gServer(), (uint32_t)w.windowNumber, want);
}
static inline void SettleAll(NSWindow* w) {
  Settle(w);
  for (NSWindow* child in w.childWindows) SettleAll(child);
}
// The app sets its window's alpha itself (0 under --intra-background, after its first frame): on no display a window has
// alpha 1 so it can be pictured, on a display 0 always. Once the drive has gone off every display that holds for every
// window, not only the first: one swapped into the first one's frame (a profile or the private window) or a popup on it
// is off every display too, and at alpha 0 it would capture as empty pixels.
static inline void DSetAlpha(NSWindow* w, SEL sel, CGFloat a) {
  objc_setAssociatedObject(w, &gWanted, @(gOffWin ? 1 : a), OBJC_ASSOCIATION_RETAIN);
  Settle(w);
}

// ---- The second guard

static _Atomic int gFound;  // how many windows it had to make clear: none, as long as the rule holds
static inline void CatchSeen(void) {
  uint32_t ids[256];
  int n = 0;
  if (!gUnseen || gServerShows(gServer(), gServer(), 256, ids, &n)) return;
  for (int i = 0; i < n; i++) {
    uint32_t it = ids[i];
    float alpha = 1;
    if (!gServerAlpha(gServer(), it, &alpha) && alpha <= 0) continue;
    gServerSetAlpha(gServer(), it, 0);
    gFound++;
    CGRect at = CGRectNull;
    gServerBounds(gServer(), it, &at);
    NSString* where = [NSString stringWithFormat:@"window %u was at alpha %g, by the server at %@ in the Spaces %@", it, alpha, NSStringFromRect(at),
                                                 [SpacesOf(it) componentsJoinedByString:@" and "]];
    dispatch_async(dispatch_get_main_queue(), ^{
      NSWindow* w = [NSApp windowWithWindowNumber:it];
      fprintf(stderr, "Error: a window of the test came out, and was made clear: %s; it is %s '%s' at %s, level %ld, behaviour %lu\n", where.UTF8String,
              w ? class_getName(w.class) : "no window of AppKit's", w.title.UTF8String ?: "", NSStringFromRect(w.frame).UTF8String, (long)w.level, (unsigned long)w.collectionBehavior);
      if (w) Settle(w);
    });
  }
}
// What the watching costs, in ns of processor: it is not the app's.
static _Atomic uint64_t gTurnCost, gEyeCost;
static inline void Guard(void) {
  CFRunLoopObserverRef turn = CFRunLoopObserverCreateWithHandler(NULL, kCFRunLoopBeforeSources | kCFRunLoopBeforeWaiting, YES, LONG_MAX, ^(CFRunLoopObserverRef o, CFRunLoopActivity a) {
    uint64_t began = clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID);
    CatchSeen();
    for (NSWindow* w in gWaiting.allObjects) Settle(w);
    gTurnCost += clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID) - began;
  });
  CFRunLoopAddObserver(CFRunLoopGetMain(), turn, kCFRunLoopCommonModes);
  CFRelease(turn);
  // Beside it, for a turn that lasts.
  NSThread* eye = [[NSThread alloc] initWithBlock:^{ for (;; usleep(10000)) @autoreleasepool { CatchSeen(); gEyeCost = clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID); } }];
  eye.qualityOfService = NSQualityOfServiceUserInteractive;
  [eye start];
}

// ---- Every way a window comes on screen or moves goes through these, menus and panels included, and they run before the
// window server hears of it.

static IMP gDoOrder, gSetFrame, gMove, gRealFrame, gBehave, gOnActive;
// AppKit lets the server hear up to 0.3 s late that a window went out. One ordered in again meanwhile came in after its place
// was asked for, and macOS moves a window to the person's Space as it comes in. Told here, it is out at once.
static inline void OutAll(NSWindow* w) {
  if (!w.visible && OrderedIn(w.windowNumber)) gServerOrder(gServer(), (uint32_t)w.windowNumber, 0, 0);
  for (NSWindow* child in w.childWindows) OutAll(child);
}
// Which of them were out before an order and are in after it.
static inline void ListOut(NSWindow* w, NSMutableArray* out) {
  if (!w.visible) [out addObject:w];
  for (NSWindow* child in w.childWindows) ListOut(child, out);
}
static inline void DDoOrder(NSWindow* w, SEL sel, id order) {
  NSMutableArray<NSWindow*>* out = [NSMutableArray array];
  ListOut(w, out);
  ClearAll(w);
  OutAll(w);
  Unsee(w);
  NSInteger n = w.windowNumber;
  float alpha = 1;
  if (n > 0 && (gServerAlpha(gServer(), (uint32_t)n, &alpha) || alpha > 0 || (!w.visible && OrderedIn(n)))) {
    fprintf(stderr, "Error: window %ld is not ordered: the window server does not have it clear and out\n", (long)n);
    return;
  }
  ((void (*)(id, SEL, id))gDoOrder)(w, sel, order);
  [CATransaction flush];
  OutAll(w);
  for (NSWindow* one in out) if (one.visible) Hold(one, kComesIn);
  SettleAll(w);
}
// What a window says of Spaces puts it in others, some of them only as it is ordered in again: that part is not passed on.
static const NSWindowCollectionBehavior kOtherSpaces = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorMoveToActiveSpace | NSWindowCollectionBehaviorStationary |
                                                       NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorCanJoinAllApplications;
static inline void DBehave(NSWindow* w, SEL sel, NSWindowCollectionBehavior b) {
  Clear(w);
  ((void (*)(id, SEL, NSWindowCollectionBehavior))gBehave)(w, sel, b & ~kOtherSpaces);
  Settle(w);
}
// A window in the unseen Space is, for the app, on the Space in front: Chromium hangs a popup on its window only there
// (native_widget_ns_window_bridge.mm, OrderChildren), and no walk could see one (#2568).
static inline BOOL DOnActive(NSWindow* w, SEL sel) { return Kept(w.windowNumber) || ((BOOL (*)(id, SEL))gOnActive)(w, sel); }
// Under every public way to place a window, an animated one included.
static inline void DSetFrame(NSWindow* w, SEL sel, NSRect f) {
  ClearAll(w);
  ((void (*)(id, SEL, NSRect))gSetFrame)(w, sel, f);
  SettleAll(w);
}
static inline void DRealFrame(NSWindow* w, SEL sel, NSRect f) {
  ClearAll(w);
  ((void (*)(id, SEL, NSRect))gRealFrame)(w, sel, f);
  SettleAll(w);
}
static inline void DMove(NSWindow* w, SEL sel, NSRect f, BOOL group) {
  ClearAll(w);
  ((void (*)(id, SEL, NSRect, BOOL))gMove)(w, sel, f, group);
  SettleAll(w);
}
// The Dock takes a window that is minimised and draws it going there. Here it goes away and comes back, and is told so.
static char gMinimised;
static inline void DMinimise(NSWindow* w, SEL sel, id sender) {
  if (!w.visible) return;
  [NSNotificationCenter.defaultCenter postNotificationName:NSWindowWillMiniaturizeNotification object:w];
  [w orderOut:nil];
  objc_setAssociatedObject(w, &gMinimised, @YES, OBJC_ASSOCIATION_RETAIN);
  [NSNotificationCenter.defaultCenter postNotificationName:NSWindowDidMiniaturizeNotification object:w];
}
// AppKit calls this too, for a minimised window that is ordered in.
static inline void DBringBack(NSWindow* w, SEL sel, id sender) {
  if (!w.miniaturized) return;
  objc_setAssociatedObject(w, &gMinimised, nil, OBJC_ASSOCIATION_RETAIN);
  [w orderFront:nil];
  [NSNotificationCenter.defaultCenter postNotificationName:NSWindowDidDeminiaturizeNotification object:w];
}
static inline BOOL DMinimised(NSWindow* w, SEL sel) { return objc_getAssociatedObject(w, &gMinimised) != nil; }
// A frame changed through a window's animator is moved by the window server, step by step, with no
// call here: with no animation to run, the change goes through the calls above at once.
static inline id DNoAnimation(id self, SEL sel, NSString* key) { return nil; }

static inline IMP SwapWindow(SEL sel, IMP mine) {
  Method m = class_getInstanceMethod(NSWindow.class, sel);
  if (m) return method_setImplementation(m, mine);
  // Without it a window could be seen, so the run ends here instead.
  fprintf(stderr, "FAIL this macOS has no -[NSWindow %s]; windows cannot be held off the display\n", sel_getName(sel));
  _exit(70);
}
static inline void HoldWindows(void) {
  FindServer();
  gWaiting = [NSHashTable weakObjectsHashTable];
  SwapWindow(@selector(animationForKey:), (IMP)DNoAnimation);
  gSetAlpha = SwapWindow(@selector(setAlphaValue:), (IMP)DSetAlpha);
  gSetFrame = SwapWindow(sel_registerName("_setFrame:"), (IMP)DSetFrame);
  gRealFrame = SwapWindow(sel_registerName("_reallySetFrame:"), (IMP)DRealFrame);
  gMove = SwapWindow(sel_registerName("_cgsMoveWindow:moveGroup:"), (IMP)DMove);
  gDoOrder = SwapWindow(sel_registerName("_doOrderWindow:"), (IMP)DDoOrder);
  gOnActive = SwapWindow(@selector(isOnActiveSpace), (IMP)DOnActive);
  gBehave = SwapWindow(@selector(setCollectionBehavior:), (IMP)DBehave);
  SwapWindow(@selector(miniaturize:), (IMP)DMinimise);
  SwapWindow(@selector(deminiaturize:), (IMP)DBringBack);
  SwapWindow(@selector(isMiniaturized), (IMP)DMinimised);
}

static inline void MoveOff(NSWindow* w) {
  NSRect all = NSZeroRect;
  for (NSScreen* s in NSScreen.screens) all = NSUnionRect(all, s.frame);
  w.alphaValue = 0;
  [w setFrameOrigin:NSMakePoint(NSMaxX(all) + 4000, NSMinY(all))];
}

// Takes the window away and ends the run when it is on a display, clear as it is there.
static inline void EndIfShown(NSWindow* w) {
  if (!w.screen && !OnAnyScreen(w.frame)) return;
  NSString* at = NSStringFromRect(w.frame);
  [w orderOut:nil];
  fprintf(stderr, "FAIL the window came onto a display, at %s: it is taken away and the run ends\n", at.UTF8String);
  fflush(NULL);
  _exit(70);
}

// Takes a window of the test's own off every display, for as long as it lives. The caller orders it in after this.
static inline void StayOff(NSWindow* w) {
  LetGo(w);
  gOffWin = w;
  MoveOff(w);
  EndIfShown(w);
  __weak NSWindow* weak = w;
  void (^look)(NSNotification*) = ^(NSNotification* n) { if (weak) EndIfShown(weak); };
  NSNotificationCenter* told = NSNotificationCenter.defaultCenter;
  for (NSNotificationName name in @[ NSWindowDidMoveNotification, NSWindowDidResizeNotification, NSWindowDidChangeScreenNotification, NSWindowDidUpdateNotification ])
    [told addObserverForName:name object:w queue:nil usingBlock:look];
  [told addObserverForName:NSApplicationDidChangeScreenParametersNotification object:nil queue:nil usingBlock:look];
  w.alphaValue = 1;
}
