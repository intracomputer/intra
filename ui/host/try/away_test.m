// Proves away.h by what the window server says, on windows of 1 x 1 px with nothing drawn: one that got out would show nothing.
//   away_test        no way in, out or about shows a window, and the guard behind it finds one put out on purpose: exits 0
//                    and a panel that asks for a file is answered with none shown, neither by us nor by the program macOS draws it in
//   away_test back   a window that is moved back onto a display ends the run: exits 70
#include "away.h"
#include "panel.h"
#include <libproc.h>
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <pthread.h>

static int gFailed;
static void Say(BOOL ok, NSString* what) {
  if (!ok) gFailed++, printf("FAIL %s\n", what.UTF8String);
}
// The server hears of a window a moment later.
static void Turn(void) {
  [CATransaction flush];
  [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
}
static float AlphaOf(NSWindow* w) {
  float a = -1;
  gServerAlpha(gServer(), (uint32_t)w.windowNumber, &a);
  return a;
}
// Whether the window server has it among what is on the displays, clear or not.
static BOOL Shown(NSWindow* w) {
  Turn();
  for (NSDictionary* one in CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID)))
    if ([one[(id)kCGWindowNumber] integerValue] == w.windowNumber) return YES;
  return NO;
}
static NSWindow* Dot(NSPoint at, BOOL later) {
  NSWindow* w = [[NSWindow alloc] initWithContentRect:(NSRect){at, {1, 1}} styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:later];
  w.releasedWhenClosed = NO;
  w.opaque = NO;
  w.backgroundColor = NSColor.clearColor;
  w.hasShadow = NO;
  w.ignoresMouseEvents = YES;
  return w;
}
static const NSPoint kOn = {100, 100};
static NSPoint Off(void) {
  NSRect all = NSZeroRect;
  for (NSScreen* s in NSScreen.screens) all = NSUnionRect(all, s.frame);
  return NSMakePoint(NSMaxX(all) + 4000, NSMinY(all));
}
// Up, and nowhere a person can come to: at once by the server's word, and still a moment later. Off every display it can be pictured.
static void Away(NSWindow* w, NSString* when) {
  BOOL off = !OnAnyScreen(w.frame);
  for (int i = 0; i < 2; i++) {
    Say(w.visible, [when stringByAppendingString:@": it is up"]);
    Say(AlphaOf(w) <= 0 || Unseen(w.windowNumber), [when stringByAppendingString:@": it is clear, or away by the server's word"]);
    if (i) break;
    BOOL home = NO;
    for (int j = 0; j < 20 && !home; j++) home = !Shown(w) && Kept(w.windowNumber);
    Say(home, [when stringByAppendingString:@": it is in our Space alone and on no display"]);
  }
  // AppKit may still tell the server of an alpha of 0 from before, up to 0.3 s late.
  for (int i = 0; i < 20 && off && AlphaOf(w) < 1; i++) Turn();
  Say(AlphaOf(w) == (off ? 1 : 0) && w.alphaValue == (off ? 1 : 0), [NSString stringWithFormat:@"%@: it has alpha %g, %s", when, AlphaOf(w), off ? "off every display" : "on one"]);
}
// Every way, at a place on a display and at one on none.
static void Ways(NSPoint at) {
  NSString* on = OnAnyScreen((NSRect){at, {1, 1}}) ? @"on a display" : @"off every display";
  NSString* (^when)(NSString*) = ^(NSString* what) { return [NSString stringWithFormat:@"%@, %@", what, on]; };
  NSWindow* w = Dot(at, NO);
  [w orderBack:nil];
  Away(w, when(@"ordered in"));
  [w orderOut:nil];
  Say(AlphaOf(w) == 0, when(@"ordered out, it is clear"));
  [w orderFront:nil];
  Away(w, when(@"ordered out and in"));

  // macOS puts this one back into the person's Space each time it comes in. The app cannot ask for it any more; macOS is asked directly.
  w.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces;
  Away(w, when(@"when it asks for every Space"));
  ((void (*)(id, SEL, NSWindowCollectionBehavior))gBehave)(w, @selector(setCollectionBehavior:), NSWindowCollectionBehaviorMoveToActiveSpace);
  for (int i = 0; i < 3; i++) {
    [w orderOut:nil];
    [w orderFront:nil];
    Away(w, when(@"put back by macOS as it comes in"));
  }

  // The private window over the first one: one goes as the other comes, a third beside them.
  NSWindow *private = Dot(at, NO), *second = Dot(at, NO);
  [private orderFront:nil];
  [w orderOut:nil];
  [second orderFront:nil];
  [private close];
  [w orderFront:nil];
  Away(w, when(@"back as another closes beside a second"));
  Away(second, when(@"the second"));
  [second close];
  Away(w, when(@"alone again"));
  [private orderFront:nil];
  Away(private, when(@"closed and ordered in"));
  [private close];

  // Moved with what hangs on it, which moves with no call of its own.
  NSWindow* popup = Dot(at, NO);
  [w addChildWindow:popup ordered:NSWindowAbove];
  Away(popup, when(@"a popup"));
  [w setFrameOrigin:kOn];
  Away(w, @"moved onto a display with its popup"), Away(popup, @"the popup moved with it");
  [w setFrameOrigin:Off()];
  Away(w, @"moved off with its popup"), Away(popup, @"the popup moved off with it");
  [w orderOut:nil];
  [w setFrameOrigin:at];
  [w orderFront:nil];
  Away(w, when(@"moved while it was out")), Away(popup, when(@"and its popup"));
  [w removeChildWindow:popup];
  [popup close];

  NSRect was = w.frame;
  [w setFrame:(NSRect){kOn, {2, 2}} display:YES animate:YES];
  Away(w, @"given a frame on a display");
  [w setFrame:was display:YES];
  Away(w, when(@"given its frame back"));
  w.level = NSFloatingWindowLevel;
  Away(w, when(@"on another level"));

  __block int told = 0;
  NSNotificationCenter* tell = NSNotificationCenter.defaultCenter;
  id a = [tell addObserverForName:NSWindowDidMiniaturizeNotification object:w queue:nil usingBlock:^(NSNotification* n) { told += 1; }];
  id b = [tell addObserverForName:NSWindowDidDeminiaturizeNotification object:w queue:nil usingBlock:^(NSNotification* n) { told += 10; }];
  [w miniaturize:nil];
  Say(w.miniaturized && !w.visible && !Shown(w) && told == 1, when(@"minimised, it is gone and told so once"));
  [w deminiaturize:nil];
  Away(w, when(@"brought back"));
  Say(!w.miniaturized && told == 11, when(@"and told that once"));
  [tell removeObserver:a], [tell removeObserver:b];
  [w close];

  NSWindow* late = Dot(at, YES);
  [late orderBack:nil];
  Away(late, when(@"one macOS makes only as it is ordered in"));
  [late close];
  w = Dot(at, NO);
  [w orderFront:nil];
  Away(w, when(@"one made anew"));
  [w close];
}

// macOS draws a file panel in a program of its own, which no list of our windows has. This one looks at both from a thread of its own, as
// often as macOS lets it, and keeps each window of ours and of that program that is new on a display.
@interface Watch : NSObject
@property NSMutableSet<NSString*>* shown;
@property double apart;  // the longest time between two looks, in ms
@property int late;      // how often two were a frame apart or more: what is shown for one frame could come and go there
@property int unasked;   // came and went before macOS said whose it was
@property (atomic) int looks;
@property (atomic) BOOL stop, ended;
@end
static BOOL DrawsPanels(pid_t pid) {
  char path[PROC_PIDPATHINFO_MAXSIZE] = "";
  if (proc_pidpath(pid, path, sizeof path) <= 0 || !strstr(path, "openAndSavePanelService")) return NO;
  // Not the one of a panel the person has up in another app.
  pid_t (*who)(pid_t) = (pid_t (*)(pid_t))dlsym(RTLD_DEFAULT, "responsibility_get_pid_responsible_for_pid");
  return !who || who(pid) == who(getpid());
}
// How many windows that program has anywhere, shown or not.
static int Drawn(void) {
  int n = 0;
  for (NSDictionary* one in CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionAll, kCGNullWindowID))) n += DrawsPanels([one[(id)kCGWindowOwnerPID] intValue]);
  return n;
}
static double gFrame;  // of the quickest display, in ms
@implementation Watch
- (instancetype)init {
  self = [super init];
  _shown = [NSMutableSet set];
  [NSThread detachNewThreadSelector:@selector(look) toTarget:self withObject:nil];
  while (self.looks < 2) usleep(500);
  return self;
}
- (void)look {
  mach_timebase_info_data_t t;
  mach_timebase_info(&t);
  double ms = 1e6 * t.denom / t.numer;
  // A frame's share of a processor even on a Mac that has none to spare.
  thread_time_constraint_policy_data_t soon = {4 * ms, 1 * ms, 3 * ms, 1};
  thread_policy_set(pthread_mach_thread_np(pthread_self()), THREAD_TIME_CONSTRAINT_POLICY, (thread_policy_t)&soon, THREAD_TIME_CONSTRAINT_POLICY_COUNT);
  NSMutableIndexSet* known = [NSMutableIndexSet indexSet];
  for (double last = CACurrentMediaTime(); !self.stop; self.looks++) {
    @autoreleasepool {
      NSArray* all = CFBridgingRelease(CGWindowListCreate(kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
      for (CFIndex i = 0; i < CFArrayGetCount((__bridge CFArrayRef)all); i++) {
        const void* number = CFArrayGetValueAtIndex((__bridge CFArrayRef)all, i);
        if ([known containsIndex:(NSUInteger)number]) continue;
        [known addIndex:(NSUInteger)number];
        CFArrayRef ask = CFArrayCreate(NULL, &number, 1, NULL);
        NSDictionary* one = [CFBridgingRelease(CGWindowListCreateDescriptionFromArray(ask)) firstObject];
        CFRelease(ask);
        pid_t pid = [one[(id)kCGWindowOwnerPID] intValue];
        BOOL ours = pid == getpid();
        if (!one) self.unasked++;
        // Ours that were up as the watch began are no news; one of the panel's program always is.
        else if (DrawsPanels(pid) || (ours && self.looks)) [self.shown addObject:[NSString stringWithFormat:@"%@ %@", ours ? @"ours" : @"the panel program's", one[(id)kCGWindowBounds]]];
      }
      double now = CACurrentMediaTime();
      if (self.looks) self.apart = MAX(self.apart, (now - last) * 1000), self.late += (now - last) * 1000 >= gFrame;
      last = now;
      usleep(1000);
    }
  }
  self.ended = YES;
}
- (void)end {
  self.stop = YES;
  while (!self.ended) usleep(500);
}
@end

static void Panels(void) {
  HoldPanels();
  NSWindow* on = Dot(Off(), NO);
  [on orderBack:nil];
  Away(on, @"what a panel hangs on");
  __block NSModalResponse said;
  __block NSArray* got;
  int found = 0;
  for (NSString* kind in @[ @"open", @"save" ])
    for (NSString* way in @[ @"by itself", @"as a sheet", @"in the middle of a turn" ]) {
      NSString* (^what)(NSString*) = ^(NSString* then) { return [NSString stringWithFormat:@"%@ panel, %@: %@", kind, way, then]; };
      double apart = 0;
      int rounds = 0, looks = 0, late = 0, drawn = 0, unasked = 0;
      // A busy Mac answers some looks late, and never at the same step each time: again, until a round had none, or three.
      for (BOOL blind = YES; blind && rounds < 3; rounds++) {
        Watch* watch = [Watch new];
        BOOL opens = [kind isEqualToString:@"open"], waits = ![way hasSuffix:@"turn"];
        NSSavePanel* p = opens ? [NSOpenPanel openPanel] : [NSSavePanel savePanel];
        if (opens) ((NSOpenPanel*)p).canChooseFiles = NO, ((NSOpenPanel*)p).canChooseDirectories = YES;
        else p.nameFieldStringValue = @"tides.pdf";
        for (int answered = 0; answered < 2; answered++) {
          said = 7, got = nil;
          void (^done)(NSModalResponse) = ^(NSModalResponse r) { said = r; got = opens ? ((NSOpenPanel*)p).URLs : p.URL ? @[ p.URL ] : @[]; };
          if (!waits) done([p runModal]);
          else if ([way hasPrefix:@"by"]) [p beginWithCompletionHandler:done];
          else [p beginSheetModalForWindow:on completionHandler:done];
          for (int j = 0; j < 4; j++) Turn();
          if (waits) {
            Say(said == 7 && !p.visible && !on.attachedSheet, what(@"it waits unseen"));
            Say([TellPanel() isEqualToString:opens ? @"open, folders, one" : @"save, named tides.pdf"], what([@"it tells what it is: " stringByAppendingString:TellPanel()]));
            answered ? AnswerPanel(@[ [NSURL fileURLWithPath:@"/tmp"] ]) : opens ? AnswerPanel(nil) : [p cancel:nil];
          }
          BOOL chosen = answered && waits;
          Say(said == (chosen ? NSModalResponseOK : NSModalResponseCancel) && got.count == (chosen ? 1 : 0) && !gPanel, what(chosen ? @"it is answered" : @"it is cancelled"));
          Turn();
        }
        drawn = MAX(drawn, Drawn());
        [watch end];
        blind = watch.late > 0, late += watch.late, apart = MAX(apart, watch.apart), looks += watch.looks, unasked += watch.unasked;
        Say(!watch.shown.count, what([@"a window came: " stringByAppendingString:[watch.shown.allObjects componentsJoinedByString:@", "]]));
        if (watch.shown.count) return;
      }
      found += drawn;
      printf("%s\n", what([NSString stringWithFormat:@"no window came, %d rounds, %d looks; %d were a frame or more late, %.1f ms at most; macOS's program for panels had %d windows, none on a display; %d came and went before macOS said whose", rounds, looks, late, apart, drawn, unasked]).UTF8String);
      fflush(stdout);
    }
  Say(found, @"macOS's program for panels was found, or nobody watched it");
  [on close];
}

int main(int argc, char** argv) {
  @autoreleasepool {
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
    NSRect away = NSMakeRect(-20000, -20000, 1200, 800);
    // Never ordered in.
    NSWindow* titled = [[NSWindow alloc] initWithContentRect:away styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:YES];
    titled.releasedWhenClosed = NO;
    Say(OnAnyScreen([titled constrainFrameRect:away toScreen:NSScreen.mainScreen]), @"macOS would keep a window away by itself, so this proves nothing");
    NSWindow* plain = Dot(kOn, NO);
    plain.alphaValue = 0;
    [plain orderBack:nil];
    Say(Shown(plain), @"a clear window on a display counts as shown, or the next lines prove nothing");
    for (NSScreen* one in NSScreen.screens) gFrame = 1000.0 / MAX(1000 / (gFrame ?: 1000), MAX(60, one.maximumFramesPerSecond));
    Watch* watch = [Watch new];
    NSWindow* another = Dot(kOn, NO);
    another.alphaValue = 0;
    [another orderBack:nil];
    Say(Shown(another), @"and so does one that comes later");
    [another close];
    [watch end];
    Say(watch.shown.count == 1, @"which the watch over the panels sees, or it proves nothing");
    [plain close];

    HoldWindows();
    Ways(kOn);
    // A popup hangs on its window as Chromium hangs it, in the unseen Space too, and the person stays where they are.
    uint64_t (*front)(int) = ServerCall("CGSGetActiveSpace");
    uint64_t before = front(gServer());
    NSWindow* w = Dot(kOn, NO);
    [w orderBack:nil];
    Say(w.onActiveSpace, @"to the app its Space is the one in front");
    Say(front(gServer()) == before, @"and the Space in front is the same");
    [w close];

    w = Dot(kOn, NO);
    StayOff(w);
    [w orderBack:nil];
    Say(!w.screen, @"taken off, it is on no screen");
    Away(w, @"taken off");
    LetGo(titled);
    Say(NSEqualRects([titled constrainFrameRect:away toScreen:NSScreen.mainScreen], away), @"macOS leaves one that is let go where it is put");
    if (argc > 1) [w setFrameOrigin:kOn];
    // As the driver has it, every other window has alpha 1 off every display too.
    Ways(Off());
    Say(!gFound, [NSString stringWithFormat:@"the rule held by itself: the guard behind it found %d", gFound]);

    // Put out by the server itself, past every call: the guard has it clear within the turn, and then it is brought back.
    for (int i = 0; i < 5; i++) {
      gJoin(gServer(), (__bridge CFArrayRef)@[ @(w.windowNumber) ], (__bridge CFArrayRef)@[ @(before) ]);
      gPart(gServer(), (__bridge CFArrayRef)@[ @(w.windowNumber) ], (__bridge CFArrayRef)@[ @(gUnseen) ]);
      CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, NO);
      Say(gFound > i, @"a window put into the person's Space is found");
      Away(w, @"put into the person's Space");
    }
    [w close];
    Panels();
    Say(!titled.visible, @"the large one was never shown");
    return gFailed ? 1 : 0;
  }
}
