// The window inside our real Chromium, used like a person: does it move, do its buttons act, do its edges resize?
// Loaded into the app beside the driver (chromium.sh). Every press is an event in this app's own queue, so Chromium's
// application, its window class, AppKit's title bar and our view each get it in their own turn. The person's mouse is
// never touched: what macOS does with it once the app asks (following it with the window, the Dock) is stood in for.
#import <AppKit/AppKit.h>
#import <objc/message.h>
#import <objc/runtime.h>
#include <stdatomic.h>
#include <sys/socket.h>
#include <sys/un.h>

static NSString* gDir;
static FILE* gOut;
static NSWindow* gWindow;
static NSView *gHost, *gOurs;
static BOOL gDragging;    // the app asked macOS to move the window with the mouse
static int gMinimised, gClosed, gZoomed, gFull;

static void Line(NSString* s) { fprintf(gOut, "%s\n", s.UTF8String); fflush(gOut); }
static void Snap(NSString* name);
static void Say(BOOL ok, NSString* what) {
  Line([ok ? @"ok   " : @"FAIL " stringByAppendingString:what]);
  // What it looked like. Not from the main thread, which the picture needs (Watch).
  static int failed;
  if (!ok && !NSThread.isMainThread) Snap([NSString stringWithFormat:@"fail-%d", ++failed]);
}
static void On(void (^b)(void)) { dispatch_sync(dispatch_get_main_queue(), b); }
static void Wait(double s) { usleep((useconds_t)(s * 1e6)); }
static double Now(void) { return NSProcessInfo.processInfo.systemUptime; }
static BOOL Until(double s, BOOL (^b)(void)) {
  for (double from = Now();;) {
    __block BOOL ok;
    On(^{ ok = b(); });
    if (ok || Now() - from > s) return ok;
    Wait(0.02);
  }
}

// The driver's own commands: `away`, `back`, `key` and the rest.
static NSString* Drive(NSString* command) {
  struct sockaddr_un at = {.sun_family = AF_UNIX};
  strlcpy(at.sun_path, [gDir stringByAppendingString:@"/d.sock"].fileSystemRepresentation, sizeof at.sun_path);
  int s = socket(AF_UNIX, SOCK_STREAM, 0);
  if (connect(s, (struct sockaddr*)&at, sizeof at)) return close(s), @"";
  dprintf(s, "%llu %s\n", (unsigned long long)(Now() * 1e9), command.UTF8String);
  char got[8192];
  size_t n = 0;
  for (ssize_t r; n < sizeof got - 1 && (r = read(s, got + n, sizeof got - 1 - n)) > 0;) n += r;
  got[n] = 0;
  close(s);
  return @(got);
}
// A picture of the window as macOS shows it. It takes a frame late for a window in a Space nobody sees (away.h): up to half
// a second after our renderer gave it, so a picture waits longer than that.
static void Snap(NSString* name) {
  Wait(1.2);
  // After a quiet while macOS can hold a frame back here until a picture is taken: the first one is thrown away.
  Drive([NSString stringWithFormat:@"shot %@/first.png", gDir]);
  Wait(0.5);
  Drive([NSString stringWithFormat:@"shot %@/%@.png", gDir, name]);
}
// A picture no check reads, only for who asks: TRY_PICTURES=1.
static BOOL Asked(void) { return getenv("TRY_PICTURES") != NULL; }
static void Shot(NSString* name) {
  if (Asked()) Snap(name);
}

static NSView* Named(NSView* v, NSString* name) {
  if ([NSStringFromClass(v.class) isEqualToString:name]) return v;
  for (NSView* kid in v.subviews) { NSView* f = Named(kid, name); if (f) return f; }
  return nil;
}

// ---- What macOS does, stood in for

// AppKit hands the drag to the window server, which moves the window with the person's mouse and keeps the events.
static void Dragged(NSWindow* w, SEL sel, NSEvent* e) { gDragging = YES; }
static void Minimised(NSWindow* w, SEL sel, id from) { gMinimised++; }  // it would go to the person's Dock
static SEL gCloses;
static IMP gZoom, gToggle;
static void Closed(NSWindow* w, SEL sel, id from) { gClosed++; }  // it would end the app
static void Zoomed(NSWindow* w, SEL sel, id from) { gZoomed++; ((void (*)(id, SEL, id))gZoom)(w, sel, from); }
static void Full(NSWindow* w, SEL sel, id from) { gFull++; ((void (*)(id, SEL, id))gToggle)(w, sel, from); }
static atomic_int gTurned;  // the times the window came into full screen, or out of it, and was told so
static IMP Swap(Class c, SEL sel, IMP to) { return method_setImplementation(class_getInstanceMethod(c, sel), to); }

// ---- A hand

static void Post(NSEventType t, NSPoint at, int clicks) {  // `at` from the window's top left
  On(^{
    NSPoint p = NSMakePoint(at.x, gWindow.frame.size.height - at.y);
    [NSApp postEvent:[NSEvent mouseEventWithType:t location:p modifierFlags:0 timestamp:Now() windowNumber:gWindow.windowNumber
                                         context:nil eventNumber:0 clickCount:clicks pressure:t == NSEventTypeLeftMouseUp ? 0 : 1]
             atStart:NO];
  });
}
static void Press(double x, double y, int clicks) {
  NSPoint p = NSMakePoint(x, y);
  for (int i = 1; i <= clicks; i++) { Post(NSEventTypeLeftMouseDown, p, i); Post(NSEventTypeLeftMouseUp, p, i); }
  Wait(0.25);
}
static NSRect Frame(void) {
  __block NSRect f;
  On(^{ f = gWindow.frame; });
  return f;
}
static NSString* Under(double x, double y) {
  __block NSString* s;
  On(^{ s = NSStringFromClass([[gWindow.contentView.superview hitTest:NSMakePoint(x, gWindow.frame.size.height - y)] class]) ?: @"nothing"; });
  return s;
}
// Where the hand is on the screen, told as the place in the window that is under it now. macOS resizes a moment after it
// took a pull, by the place that pull told: so each waits until the one before is taken and the window rests.
static int gPulled;
static atomic_int gTaken;
static NSEvent* (*gNext)(id, SEL, NSEventMask, NSDate*, NSRunLoopMode, BOOL);
static NSEvent* Next(id app, SEL sel, NSEventMask mask, NSDate* until, NSRunLoopMode mode, BOOL take) {
  NSEvent* e = gNext(app, sel, mask, until, mode, take);
  if (take && e.type == NSEventTypeLeftMouseDragged && e.eventNumber > gTaken) gTaken = (int)e.eventNumber;
  return e;
}
static void PostAt(NSEventType t, NSPoint screen) {
  On(^{
    NSPoint from = gWindow.frame.origin;
    [NSApp postEvent:[NSEvent mouseEventWithType:t location:NSMakePoint(screen.x - from.x, screen.y - from.y) modifierFlags:0 timestamp:Now()
                                    windowNumber:gWindow.windowNumber context:nil eventNumber:++gPulled clickCount:1 pressure:t == NSEventTypeLeftMouseUp ? 0 : 1]
             atStart:NO];
  });
}
// Pulls to a place on the screen; whether that changed the window.
static BOOL Pull(NSPoint screen, double rest) {
  NSRect was = Frame();
  PostAt(NSEventTypeLeftMouseDragged, screen);
  Until(5, ^BOOL { return gTaken >= gPulled; });
  Until(rest, ^BOOL { return !NSEqualRects(was, gWindow.frame); });
  return !NSEqualRects(was, Frame());
}
// Press, pull and let go. Once the app asked for it, the window follows the hand.
static NSSize Drag(double x, double y, double dx, double dy) {
  NSRect was = Frame();
  NSPoint at = NSMakePoint(was.origin.x + x, NSMaxY(was) - y);
  gDragging = NO;
  Post(NSEventTypeLeftMouseDown, NSMakePoint(x, y), 1);
  Wait(0.1);
  for (int i = 1; i <= 4; i++) {
    if (gDragging) On(^{ [gWindow setFrameOrigin:NSMakePoint(was.origin.x + dx * i / 4, was.origin.y - dy * i / 4)]; });
    else Pull(NSMakePoint(at.x + dx * i / 4, at.y - dy * i / 4), 0.1);
    Wait(0.03);
  }
  // Once more until one leaves the window where it was: then the edge is under the hand.
  for (int i = 0; !gDragging && i < 10 && Pull(NSMakePoint(at.x + dx, at.y - dy), 0.2); i++) Wait(0.05);
  PostAt(NSEventTypeLeftMouseUp, NSMakePoint(at.x + dx, at.y - dy));
  Wait(0.1);
  NSRect now = Frame();
  return NSMakeSize(now.origin.x - was.origin.x, was.origin.y - now.origin.y);
}
static void Moves(NSString* where, double x, double y) {
  NSString* on = Under(x, y);
  NSSize by = Drag(x, y, 40, 30);
  Say(by.width == 40 && by.height == 30, [NSString stringWithFormat:@"a drag %@ (%.0f, %.0f) moves the window: by %.0f, %.0f, on %@", where, x, y, by.width, by.height, on]);
  // Grabbed again at once: the pointer is at the same place in the window, which is no double press.
  int zoomed = gZoomed;
  by = Drag(x, y, -40, -30);
  Say(by.width == -40 && by.height == -30 && gZoomed == zoomed, [NSString stringWithFormat:@"and again at once: by %.0f, %.0f", by.width, by.height]);
}

// ---- What is there, as VoiceOver has it

static void Read(id e, NSMutableArray* out) {
  NSRect r = [gWindow convertRectFromScreen:[e accessibilityFrame]];
  r.origin.y = gWindow.frame.size.height - NSMaxY(r);
  id value = [e accessibilityValue];  // plain words are spoken by it
  NSString* name = [e accessibilityLabel] ?: [e accessibilityTitle] ?: ([value isKindOfClass:NSString.class] ? value : @"");
  [out addObject:@[ [e accessibilityRole] ?: @"", name, [NSValue valueWithRect:r], [NSString stringWithFormat:@"%@", value ?: @""] ]];
  for (id kid in [e accessibilityChildren]) Read(kid, out);
}
static NSArray* All(void) {
  NSMutableArray* out = [NSMutableArray array];
  On(^{ Read(gOurs, out); });
  return out;
}

static void Strip(NSString* when) {
  NSRect f = Frame();
  double y = 22;
  NSArray* all = All();
  // The bare places of the strip, between what stands on it.
  BOOL (^bare)(double) = ^BOOL(double x) {
    for (NSArray* a in all) {
      NSRect r = [a[2] rectValue];
      if (r.size.width < 600 && [a[1] length] && NSPointInRect(NSMakePoint(x, y), NSInsetRect(r, -4, -4))) return NO;
    }
    return YES;
  };
  double left = 90, over = 0;
  while (left < 270 && !bare(left)) left += 4;
  for (over = f.size.width - 500; over > 300 && !bare(over);) over -= 10;
  Moves([when stringByAppendingString:@", beside the three buttons"], left, y);
  Moves([when stringByAppendingString:@", over the page"], over, y);
  Moves([when stringByAppendingString:@", close to the top edge"], over, 7);
}

// Until full screen is entered or left for the `n`th time and the screen has had its picture of it, 1.2 s at most.
static void Turned(int n) {
  double from = Now();
  while (gTurned < n && Now() - from < 1.2) Wait(0.02);
  if (gTurned >= n) Wait(0.2);
}

static void Lights(NSString* when) {
  NSPoint at[3] = {{22, 22}, {45, 22}, {68, 22}};
  gClosed = gMinimised = gFull = 0;
  NSString* on = Under(22, 22);
  Press(at[0].x, at[0].y, 1);
  Say(gClosed == 1, [NSString stringWithFormat:@"%@, close closes: %d times, on %@", when, gClosed, on]);
  on = Under(45, 22);
  Press(at[1].x, at[1].y, 1);
  Say(gMinimised == 1, [NSString stringWithFormat:@"%@, minimise minimises: %d times, on %@", when, gMinimised, on]);
  on = Under(68, 22);
  int turned = gTurned;
  Press(at[2].x, at[2].y, 1);
  Say(gFull == 1, [NSString stringWithFormat:@"%@, zoom fills the screen: %d times, on %@", when, gFull, on]);
  Turned(turned + 1);
  if (gFull) { On(^{ [gWindow toggleFullScreen:nil]; }); Turned(turned + 2); }
}

// The pointer comes to rest at a point: macOS tells the owner of each area it is watching there.
static void Hover(double x, double y, BOOL in) {
  On(^{
    NSMutableArray* views = [NSMutableArray arrayWithObject:gWindow.contentView.superview];
    while (views.count) {
      NSView* v = views.lastObject;
      [views removeLastObject];
      [views addObjectsFromArray:v.subviews];
      NSPoint p = [v convertPoint:NSMakePoint(x, gWindow.frame.size.height - y) fromView:nil];
      for (NSTrackingArea* t in v.trackingAreas) {
        if (!(t.options & NSTrackingMouseEnteredAndExited) || !NSPointInRect(p, t.options & NSTrackingInVisibleRect ? v.visibleRect : t.rect)) continue;
        NSEvent* e = [NSEvent enterExitEventWithType:in ? NSEventTypeMouseEntered : NSEventTypeMouseExited
                                            location:NSMakePoint(x, gWindow.frame.size.height - y) modifierFlags:0 timestamp:Now()
                                        windowNumber:gWindow.windowNumber context:nil eventNumber:0 trackingNumber:(NSInteger)(__bridge void*)t userData:NULL];
        if (in) [t.owner mouseEntered:e]; else [t.owner mouseExited:e];
      }
    }
  });
  Wait(0.3);
}
// The pointer moves to a point: each area that watches moves there hears it, as from macOS.
static void MoveTo(double x, double y) {
  On(^{
    NSMutableArray* views = [NSMutableArray arrayWithObject:gWindow.contentView.superview];
    NSPoint at = NSMakePoint(x, gWindow.frame.size.height - y);
    NSEvent* e = [NSEvent mouseEventWithType:NSEventTypeMouseMoved location:at modifierFlags:0 timestamp:Now() windowNumber:gWindow.windowNumber
                                     context:nil eventNumber:0 clickCount:0 pressure:0];
    while (views.count) {
      NSView* v = views.lastObject;
      [views removeLastObject];
      [views addObjectsFromArray:v.subviews];
      NSPoint p = [v convertPoint:at fromView:nil];
      for (NSTrackingArea* t in v.trackingAreas)
        if ((t.options & NSTrackingMouseMoved) && NSPointInRect(p, t.options & NSTrackingInVisibleRect ? v.visibleRect : t.rect) && [t.owner respondsToSelector:@selector(mouseMoved:)]) [t.owner mouseMoved:e];
    }
  });
  Wait(0.4);
}
static NSData* Look(NSString* name) {
  NSString* png = [gDir stringByAppendingFormat:@"/%@.png", name];
  Drive([@"shot " stringByAppendingString:png]);
  NSBitmapImageRep* all = [NSBitmapImageRep imageRepWithData:[NSData dataWithContentsOfFile:png]];
  double k = all.pixelsWide / Frame().size.width;
  NSMutableData* out = [NSMutableData data];
  for (int y = 14 * k; y < 30 * k; y++)
    for (int x = 14 * k; x < 76 * k; x++) {
      NSUInteger px[5] = {0};
      [all getPixel:px atX:x y:y];
      [out appendBytes:px length:3 * sizeof *px];
    }
  return out;
}
static void Marks(NSString* when) {
  Hover(600, 400, YES);
  NSData* bare = Look(@"lights-bare");
  double x[3] = {22, 45, 68};
  NSString* name[3] = {@"close", @"minimise", @"zoom"};
  for (int i = 0; i < 3; i++)
    for (int low = 0; low < 2; low++) {
      double y = low ? 27 : 17;
      Hover(x[i], y, YES);
      BOOL marked = NO;
      for (int n = 0; n < 5 && !marked; n++) marked = ![Look(@"lights-marked") isEqualToData:bare];
      Hover(x[i], y, NO);
      for (int n = 0; n < 5 && ![Look(@"lights-after") isEqualToData:bare]; n++) Wait(0.1);
      Say(marked, [NSString stringWithFormat:@"%@, the pointer on %@'s %@ half shows the marks", when, name[i], low ? @"lower" : @"upper"]);
    }
}

// Each button in the header, pressed as a hand does: with a small pull before it lets go.
static BOOL Middle(NSString* name, double low, NSPoint* at) {
  for (NSArray* a in All()) {
    NSRect r = [a[2] rectValue];
    if (![a[1] isEqualToString:name] || NSMidY(r) > low) continue;
    *at = NSMakePoint(NSMidX(r), NSMidY(r));
    return YES;
  }
  return NO;
}
static void Header(NSArray<NSString*>* names) {
  for (NSString* name in names) {
    NSPoint p;
    if (!Middle(name, 44, &p)) { Say(NO, [@"there to press in the header: " stringByAppendingString:name]); continue; }
    NSString* was = All().description;
    NSRect frame = Frame();
    Drag(p.x, p.y, 2, 1);
    BOOL acts = Until(2, ^BOOL { NSMutableArray* now = [NSMutableArray array]; Read(gOurs, now); return ![now.description isEqualToString:was]; });
    Say(acts && NSEqualRects(frame, Frame()), [NSString stringWithFormat:@"the header's '%@' acts, and the window stays", name]);
    Wait(0.4);
  }
}

static void Edges(void) {
  On(^{ [gWindow setFrame:NSOffsetRect(gWindow.frame, 0, 120) display:YES]; });
  struct { const char* name; double x, y, dx, dy; } edge[] = {
      {"left", 1, 400, -30, 0}, {"right", -1, 400, 30, 0}, {"top", 700, 1, 0, -30}, {"bottom", 700, -1, 0, 30},
      {"bottom right", -2, -2, 30, 30}, {"top left", 2, 2, -30, -30}, {"top right", -2, 2, 30, -30}, {"bottom left", 2, -2, -30, 30}};
  for (int i = 0; i < 8; i++) {
    NSRect was = Frame();
    double x = edge[i].x < 0 ? was.size.width + edge[i].x : edge[i].x, y = edge[i].y < 0 ? was.size.height + edge[i].y : edge[i].y;
    NSString* on = Under(x, y);
    Drag(x, y, edge[i].dx, edge[i].dy);
    // The last of the drag may still be on its way when the Mac is busy.
    double w = was.size.width + fabs(edge[i].dx), h = was.size.height + fabs(edge[i].dy);
    Until(2, ^BOOL { return fabs(gWindow.frame.size.width - w) < 2 && fabs(gWindow.frame.size.height - h) < 2; });
    NSRect now = Frame();
    Say(fabs(now.size.width - was.size.width - fabs(edge[i].dx)) < 2 && fabs(now.size.height - was.size.height - fabs(edge[i].dy)) < 2,
        [NSString stringWithFormat:@"the %s edge resizes: %.0fx%.0f to %.0fx%.0f, on %@", edge[i].name, was.size.width, was.size.height,
                                   now.size.width, now.size.height, on]);
    On(^{ [gWindow setFrame:was display:YES]; });
    Wait(0.1);
  }
}

// A picture in light and in dark: chromium.py, who knows the hub, takes the wish and has it done.
static void Both(NSString* name) {
  for (NSString* mode in @[ @"light", @"dark" ]) {
    NSString* wish = [gDir stringByAppendingFormat:@"/%@.wish", mode];
    [NSData.data writeToFile:wish atomically:YES];
    Say(Until(5, ^BOOL { return access(wish.UTF8String, F_OK) != 0; }), [@"the hub takes the choice: " stringByAppendingString:mode]);
    Shot([NSString stringWithFormat:@"%@-%@", name, mode]);
    if (!Asked()) Wait(0.2);  // the screens still paint in it
  }
}

// Waits for it, wherever it stands. `Middle` asks the main thread itself, so it cannot be in an `Until`.
static BOOL Comes(NSString* name, double s, NSPoint* at) {
  for (double from = Now(); !Middle(name, 5000, at); Wait(0.05)) if (Now() - from > s) return NO;
  return YES;
}

// Until what the window reads out has stood still for half a second, as long as `cap` at most.
static void Rest(double cap) {
  NSString* was = nil;
  for (double from = Now(), since = from; Now() - from < cap; Wait(0.1)) {
    NSString* now = All().description;
    if (![now isEqualToString:was]) was = now, since = Now();
    else if (Now() - since >= 0.5) return;
  }
}

// Whether the sidebar is on screen, within so long: its search is what it always has, under the strip of the buttons.
static BOOL Side(double s) {
  for (double from = Now();; Wait(0.05)) {
    for (NSArray* a in All())
      if ([a[1] isEqualToString:@"Search"] && NSMinX([a[2] rectValue]) < 272 && NSMidY([a[2] rectValue]) > 44) return YES;
    if (Now() - from >= s) return NO;
  }
}

// A new chat from the foot's menu.
static BOOL Chat(void) {
  for (NSString* name in @[ @"New", @"New thread" ]) {
    NSPoint p;
    BOOL there = Comes(name, 3, &p);
    Say(there, [@"there to press: " stringByAppendingString:name]);
    if (!there) return NO;
    Press(p.x, p.y, 1);
    Wait(0.4);
  }
  return YES;
}
// One is written to and sent as a person does, and the scripted provider answers.
static void Written(void) {
  if (!Chat()) return;
  Both(@"new-thread");
  Drive(@"type /say The tide turns at noon.");
  Drive(@"key - enter");
  NSPoint answer;
  BOOL came = Comes(@"The tide turns at noon.", 10, &answer);
  Say(came, @"a new thread takes the words, and its answer comes");
  if (!came) for (NSArray* a in All()) Line([NSString stringWithFormat:@"  it reads: %@ '%@' = '%@'", a[0], a[1], a[3]]);
  Wait(1);
  Both(@"sent");
}

// What the screen reads out, for a step that did not find its thing.
static void Read_out(void) {
  for (NSArray* a in All()) if ([a[1] length] || [a[3] length]) Line([NSString stringWithFormat:@"  it reads: %@ '%@' = '%@' %@", a[0], a[1], a[3], NSStringFromRect([a[2] rectValue])]);
}

// The tabs the sidebar lists, and what the header says of the one in front.
static NSArray* Tabs(void) {
  // A row is told more than once, as itself and as its words: one for each height.
  NSMutableDictionary* rows = [NSMutableDictionary dictionary];
  for (NSArray* a in All()) {
    NSRect at = [a[2] rectValue];
    if (NSMidY(at) > 44 && NSMidX(at) < 206 && [@[ @"New tab", @"Tide tables", @"High water" ] containsObject:a[1]]) rows[@(lround(NSMidY(at) / 8))] = a[1];
  }
  return [rows objectsForKeys:[rows.allKeys sortedArrayUsingSelector:@selector(compare:)] notFoundMarker:@""];
}
static NSString* Says(void) {
  NSMutableArray* out = [NSMutableArray array];
  for (NSArray* a in All()) if (NSMidY([a[2] rectValue]) < 44) [out addObject:a[1]];
  return [out componentsJoinedByString:@"|"];
}
static NSMenuItem* Item(NSMenu* menu, NSInteger tag) {
  for (NSMenuItem* i in menu.itemArray) {
    if (i.tag == tag && !i.submenu) return i;
    NSMenuItem* in = i.submenu ? Item(i.submenu, tag) : nil;
    if (in) return in;
  }
  return nil;
}
// Chooses an item of the menu bar as a person does, when it is on.
static BOOL Chooses(NSInteger tag, BOOL run) {
  __block BOOL on = NO;
  On(^{
    NSMenuItem* i = Item(NSApp.mainMenu, tag);
    [i.menu update];
    on = i.enabled;
    if (on && run) [i.menu performActionForItemAtIndex:[i.menu indexOfItem:i]];
  });
  return on;
}
static const NSInteger kCloseTab = 34015, kNewWindow = 34000, kNewPrivate = 34001;

// Waits until the header says `says`, or says something else, as long as `s` at most.
static void Turns(NSString* says, BOOL same, double s) {
  for (double from = Now(); [Says() isEqualToString:says] != same && Now() - from < s;) Wait(0.05);
}
// The tabs, once the hub has told of all of them.
static NSUInteger Settled(void) {
  for (NSArray* was = nil; ![Tabs() isEqualToArray:was ?: @[]]; Wait(1)) was = Tabs();
  return Tabs().count;
}
// Cmd-W and the menu's Close Tab close the one thing that is seen, a chat, Settings or a page (#2883), and no page behind it.
static void Kept(void) {
  NSPoint p;
  Drive(@"key ctrl 1");
  Wait(0.6);
  NSString* at = [NSString stringWithContentsOfFile:[gDir stringByAppendingString:@"/pages"] encoding:NSUTF8StringEncoding error:NULL];
  for (NSString* path in @[ @"", @"high" ]) {  // the last is not the page the first tab shows
    NSString* before = Says();
    Drive(@"key cmd t");
    Turns(before, NO, 1);
    Wait(0.2);  // the address field takes the keys a moment after it shows
    Drive([NSString stringWithFormat:@"type %@%@", at, path]);
    Drive(@"key - enter");
    Say(Comes(path.length ? @"High water" : @"Tide tables", 15, &p), @"a page is open to leave behind");
    Rest(1);
  }
  NSUInteger tabs = Settled();
  NSString* says = Says();
  for (NSString* over in @[ @"a new chat", @"Settings" ]) {
    BOOL chat = [over isEqualToString:@"a new chat"];
    for (NSString* way in @[ @"the menu's Close Tab", @"Cmd-W" ]) {
      if (chat) Chat(); else Drive(@"key cmd , 43");
      Turns(says, NO, 0.8);
      Wait(0.2);
      BOOL there = ![Says() isEqualToString:says] && Chooses(kNewWindow, NO) && Chooses(kNewPrivate, NO);
      BOOL menu = [way hasPrefix:@"the menu"], ran = menu ? Chooses(kCloseTab, YES) : YES;
      if (!menu) Drive(@"key cmd w");
      Turns(says, YES, 1.6);
      NSUInteger now = Settled();
      Say(there && ran && now == tabs && [Says() isEqualToString:says], [NSString stringWithFormat:@"%@ over %@ closes that, and the page behind it is seen again: %lu tabs, now %lu; %@, then %@", way, over, tabs, now, says, Says()]);
    }
  }
  Drive(@"key cmd 1");
  Turns(says, NO, 1);
  Say(![Says() isEqualToString:says], @"in front, Cmd-1 goes to the first tab");
  Drive(@"key cmd 9");
  Turns(says, YES, 1);
  Say([Says() isEqualToString:says], @"and Cmd-9 back to the last");
  Drive(@"key cmd w");
  Say(Settled() == tabs - 1, @"Cmd-W closes it");
  Drive(@"key ctrl 2");
  Wait(0.6);
  NSString* before = Says();
  Drive(@"key cmd t");
  Turns(before, NO, 1);
  Wait(0.2);
  Drive([@"type " stringByAppendingString:at]);
  Drive(@"key - enter");
  Wait(1);
  Say(Settled() == tabs, @"over Code, Cmd-T is our own and opens one");
  Say(Chooses(kCloseTab, YES) && Settled() == tabs - 1, @"in front, the menu's Close Tab closes it");
}

// A page of this run's own server, opened from the address field as a person does, a link in it, back, and a new tab.
static void Browsed(void) {
  NSString* at = [NSString stringWithContentsOfFile:[gDir stringByAppendingString:@"/pages"] encoding:NSUTF8StringEncoding error:NULL];
  NSPoint p;
  Drive(@"key ctrl 1");
  Wait(0.6);
  Drive(@"key cmd l");
  Wait(0.3);
  Drive([@"type " stringByAppendingString:at]);
  Drive(@"key - enter");
  BOOL came = Comes(@"Tide tables", 15, &p);
  Say(came, @"a page typed into the address field opens, and its tab has its name");
  if (!came) Read_out();
  Wait(1);
  Both(@"page");
  Drive([NSString stringWithFormat:@"click %d %d", (int)(NSMinX([gHost frame]) + 420), 161]);
  BOOL high = Comes(@"High water", 10, &p);
  Say(high, @"a link in the page opens its page");
  Drive(@"key cmd [");
  Say(high && Comes(@"Tide tables", 10, &p), @"Cmd-[ goes back");
  // Its own pages, over the web page: Tools from the More menu, History by its keys.
  for (NSString* name in @[ @"More", @"Tools…" ]) {
    BOOL there = Comes(name, 3, &p);
    Say(there, [@"there to press: " stringByAppendingString:name]);
    if (!there) { Read_out(); break; }
    Press(p.x, p.y, 1);
  }
  Say(Comes(@"Import", 5, &p) && Comes(@"Close tools", 5, &p), @"Tools opens from the More menu");
  Wait(0.5);
  Both(@"tools");
  if (Middle(@"Close tools", 5000, &p)) Press(p.x, p.y, 1);
  Drive(@"key cmd y");
  Say(Comes(@"Search history", 5, &p), @"Cmd-Y opens History");
  Say(Comes(@"High water", 5, &p), @"History lists the page that was left");
  Both(@"history");
  Drive(@"key cmd w");  // a tab of its own (#2883)
  Drive(@"key cmd t");
  Wait(1);
  Both(@"new-tab");
  Drive(@"key - esc");
  // Cmd-K over the page: every place and action, then what the words find, and the tab it goes to.
  Drive(@"key cmd k");
  Say(Comes(@"Browser: New tab", 3, &p), @"Cmd-K lists what the window can do");
  Both(@"palette");
  Drive(@"type tide");
  BOOL found = Comes(@"Tabs", 5, &p);
  Say(found, @"Cmd-K finds the page by its name");
  if (!found) Read_out();
  Both(@"palette-found");
  Drive(@"key - esc");
  Wait(0.3);
  Say(!Middle(@"Browser: New tab", 5000, &p), @"Escape closes Cmd-K");
  // The closed sidebar over the web page, from the window's edge, and gone when the pointer is on the page.
  Say(Side(1), @"the open sidebar has its search");
  Drive(@"key cmd b");
  Wait(0.5);
  MoveTo(700, 500);
  Say(!Side(0), @"Cmd-B closes the sidebar");
  MoveTo(106, 22);
  Say(!Side(0.5), @"the pointer on its button does not bring it");
  MoveTo(3, 400);
  Say(Side(3), @"at the window's edge the closed sidebar comes over the page");
  MoveTo(60, 400);
  Say(Side(1), @"it stays under the pointer");
  Both(@"peek");
  Moves(@"at the edge, over the closed sidebar's place", 3, 500);
  MoveTo(700, 500);
  Wait(0.5);
  Say(!Side(0), @"it goes when the pointer is on the page");
  Drive(@"key cmd b");
  Wait(0.5);
}

// In a project that is a Git folder: its branch under the box, a reply with steps and a changed file, and the folder's changes.
static void Worked(void) {
  NSPoint p;
  if (!Chat()) return;
  BOOL there = Comes(@"From main", 5, &p);
  Say(there, @"a new thread in a Git folder shows its branch");
  if (!there) Read_out();
  Both(@"git-project");
  Drive(@"type Check the tide table");
  Drive(@"key - enter");
  there = Comes(@"You said: Check the tide table", 10, &p);
  Say(there, @"a reply with steps comes");
  if (!there) Read_out();
  Wait(1);
  Both(@"steps");
  Drive(@"type /say Low water is at 06:12.");
  Drive(@"key - enter");
  there = Comes(@"Low water is at 06:12.", 10, &p);
  Say(there, @"a second message goes out right after, with no press on the box");
  // The first chat works in the folder itself, whose table is changed.
  if (Middle(@"Draw the tide chart", 900, &p)) Press(p.x, p.y, 1);
  Wait(0.8);
  Drive(@"type /edit tides.md");
  Drive(@"key - enter");
  there = Comes(@"Changed it.", 10, &p);
  Say(there, @"a reply that changed a file comes");
  if (!there) Read_out();
  Wait(1);
  Both(@"changed-file");
  if (Middle(@"Panel", 44, &p)) Press(p.x, p.y, 1);
  Wait(1.5);
  there = Comes(@"tides.md", 5, &p);
  Say(there, @"the panel lists the folder's changed file");
  Both(@"changes");
  if (Middle(@"Panel", 44, &p)) Press(p.x, p.y, 1);
  Wait(0.5);
}

// Where something in the header starts; -1 when it is not there.
static double Starts(NSString* name) {
  for (NSArray* a in All()) if ([a[1] hasPrefix:name] && NSMidY([a[2] rectValue]) < 44) return NSMinX([a[2] rectValue]);
  return -1;
}
// The two sides as they stand: the header starts beside the sidebar, the first tab at the panel's start.
static NSArray* Sides(void) { return @[ @(Starts(@"Breadcrumb")), @(Starts(@"Diff")) ]; }

// The window in full screen, as the driver stands in for it: no display and no Space of its own. What macOS does there
// besides is done here by hand: it keeps the title bar away, and brings it in with the menu bar.
static NSView* Bar(void) { return [gWindow standardWindowButton:NSWindowCloseButton].superview; }
static BOOL Glazed(void) {  // the glass shows as far as the window goes
  __block BOOL is;
  On(^{ NSView* v = [((NSView*)gOurs).superview valueForKey:@"glass"]; is = NSEqualSizes(v.layer.mask.frame.size, gWindow.frame.size) && NSEqualSizes(v.frame.size, gWindow.frame.size); });
  return is;
}
static void Filled(void) {
  double home = Starts(@"Sidebar (⌘B)");
  int turned = gTurned;
  On(^{ [gWindow toggleFullScreen:nil]; });
  Turned(turned + 1);
  On(^{ Bar().hidden = YES; });
  double there = Starts(@"Sidebar (⌘B)");
  Say(home > 90 && there == 12, [NSString stringWithFormat:@"in full screen the sidebar's button takes their room: %.0f, then %.0f", home, there]);
  Say(Glazed(), @"and the frame reaches the top");
  Shot(@"full");
  On(^{ Bar().hidden = NO; });
  Hover(700, 2, YES);
  Say(Starts(@"Sidebar (⌘B)") == home && Starts(@"Breadcrumb") > home, @"brought in with the menu bar they have their room, and the header stays");
  Shot(@"full-buttons");
  Hover(700, 2, NO);
  On(^{ Bar().hidden = YES; });
  Wait(0.3);
  Say(Starts(@"Sidebar (⌘B)") == there, @"and gone again, the button takes it back");
  On(^{ Bar().hidden = NO; [gWindow toggleFullScreen:nil]; });
  Turned(turned + 2);
  Say(Starts(@"Sidebar (⌘B)") == home, @"out of full screen all is where it was");
}

// The window as a person leaves it: a chat open, both sides dragged, the sidebar closed. Then Cmd-Q.
static void Left(void) {
  NSPoint p;
  Drive(@"key ctrl 2");
  Wait(0.6);
  if (Comes(@"Draw the tide chart", 3, &p)) Press(p.x, p.y, 1);
  Rest(0.8);
  if (Starts(@"Diff") < 0 && Middle(@"Panel", 44, &p)) Press(p.x, p.y, 1);
  Rest(0.8);
  NSArray* was = Sides();
  Drag([was[0] doubleValue] - 17, 500, 40, 0);
  Drag([was[1] doubleValue] - 6, 500, -60, 0);
  Wait(0.5);
  NSArray* now = Sides();
  Say(fabs([now[0] doubleValue] - [was[0] doubleValue] - 40) < 2 && fabs([was[1] doubleValue] - [now[1] doubleValue] - 60) < 2,
      [NSString stringWithFormat:@"both sides are dragged: %@ to %@", [was componentsJoinedByString:@", "], [now componentsJoinedByString:@", "]]);
  [now writeToFile:[gDir stringByAppendingString:@"/sides.plist"] atomically:YES];
  Drive(@"key cmd b");
  Wait(0.6);
  Shot(@"left");
  Line(@"done");
  while (access([gDir stringByAppendingString:@"/quit"].UTF8String, F_OK)) Wait(0.05);
  Drive(@"key cmd q");
}
// Two quick presses on the bare strip zoom once, and on our own button there they do nothing to the window.
static void Twice(NSString* when) {
  // Over Code: in Browser the open page's address has the whole strip.
  Drive(@"key ctrl 2");
  Wait(0.6);
  gZoomed = 0;
  NSRect was = Frame();
  Press(900, 22, 2);
  Wait(0.5);
  Say(gZoomed == 1 && !NSEqualRects(was, Frame()), [NSString stringWithFormat:@"%@ a double press zooms: %d times, %@ to %@", when, gZoomed, NSStringFromRect(was), NSStringFromRect(Frame())]);
  On(^{ [gWindow setFrame:was display:YES]; });
  Wait(0.3);
  NSPoint p;
  BOOL there = Middle(@"Sidebar (⌘B)", 44, &p);
  if (there) Press(p.x, p.y, 2);
  Wait(0.5);
  Say(there && gZoomed == 1 && NSEqualRects(was, Frame()), [NSString stringWithFormat:@"%@ one on the sidebar's button does not: %d times, now %@", when, gZoomed, NSStringFromRect(Frame())]);
}

// The next start on the same data, in light.
static void Again(void) {
  NSPoint p;
  BOOL there = Comes(@"Thread actions: Draw the tide chart", 5, &p);
  if (!there) Read_out();
  Say(there, @"after a quit and a start the chat is open again");
  Say(!Side(0), @"the sidebar is still closed");
  Shot(@"again");
  Drive(@"key cmd b");
  if (Starts(@"Diff") < 0 && Middle(@"Panel", 44, &p)) Press(p.x, p.y, 1);
  Rest(1);
  NSArray *was = [NSArray arrayWithContentsOfFile:[gDir stringByAppendingString:@"/sides.plist"]], *now = Sides();
  BOOL same = was && fabs([now[0] doubleValue] - [was[0] doubleValue]) < 1 && fabs([now[1] doubleValue] - [was[1] doubleValue]) < 1;
  Say(same, [NSString stringWithFormat:@"both sides are as wide as they were left: %@, now %@", [was componentsJoinedByString:@", "], [now componentsJoinedByString:@", "]]);
  if (!same) Read_out();
  Shot(@"again-open");
  Twice(@"in a light start");
  Line(@"done");
}

// The window itself: it moves, its three buttons act, its edges resize, also in full screen.
static void Window(void) {
  Shot(@"open");
  Strip(@"in front");
  Marks(@"in front");
  Lights(@"in front");
  Strip(@"back from full screen");
  Drive(@"away");
  Strip(@"not in front");
  Lights(@"not in front");
  Marks(@"not in front");
  Drive(@"back");
  Drive(@"key cmd b");
  Wait(0.6);
  Shot(@"closed");
  Strip(@"with the sidebar closed");
  Drive(@"key cmd b");
  Drive(@"key ctrl 2");
  Wait(1);
  Shot(@"code");
  Strip(@"over Code");
  Filled();
  Drive(@"key ctrl 1");
  Wait(0.6);
  Edges();
  Shot(@"window");
}

// Code: chats written and worked in, then the header over an open panel.
static void Chats(void) {
  Drive(@"key ctrl 2");
  Wait(1);
  Written();
  Worked();
  Drive(@"key ctrl 2");
  Wait(0.6);
  NSPoint chat;
  if (Middle(@"Draw the tide chart", 900, &chat)) Press(chat.x, chat.y, 1);
  Wait(0.8);
  Header(@[ @"Panel" ]);
  Shot(@"panel");
  Strip(@"beside an open panel");
  Header(@[ @"Files", @"Maximize panel", @"Restore panel size", @"New tab" ]);
  Drive(@"key - esc");
  Header(@[ @"Panel", @"Sidebar (⌘B)", @"Sidebar (⌘B)" ]);
  Twice(@"in dark");
}

static void Go(void) {
  while (access([gDir stringByAppendingString:@"/go"].UTF8String, F_OK)) Wait(0.05);
  On(^{
    for (NSWindow* w in NSApp.orderedWindows) {
      NSView* host = w.isVisible ? Named(w.contentView.superview, @"IntraView") ?: Named(w.contentView.superview, @"RuneSpikeView") : nil;
      if (host) { gWindow = w; gHost = host; gOurs = Named(host, @"UiEmbeddedMetalView") ?: host; break; }
    }
    gNext = (void*)Swap(NSApplication.class, @selector(nextEventMatchingMask:untilDate:inMode:dequeue:), (IMP)Next);
    Swap(NSWindow.class, @selector(performWindowDragWithEvent:), (IMP)Dragged);
    Swap(NSWindow.class, @selector(miniaturize:), (IMP)Minimised);
    gZoom = Swap(NSWindow.class, @selector(zoom:), (IMP)Zoomed);
    gToggle = Swap(NSWindow.class, @selector(toggleFullScreen:), (IMP)Full);
    for (NSString* name in @[ NSWindowDidEnterFullScreenNotification, NSWindowDidExitFullScreenNotification ])
      [NSNotificationCenter.defaultCenter addObserverForName:name object:gWindow queue:nil usingBlock:^(NSNotification* told) { gTurned++; }];
    gCloses = [gWindow standardWindowButton:NSWindowCloseButton].action;
    Swap(NSWindow.class, gCloses, (IMP)Closed);
  });
  Until(15, ^BOOL { return [[gOurs accessibilityChildren] count] > 0; });
  Rest(3);
  if (getenv("WALK_AGAIN")) return Again();
  // Each part is played on an app of its own (chromium.sh), so none needs what another left.
  NSString* part = @(getenv("WALK_PART") ?: "");
  if ([part isEqualToString:@"left"]) return Left();
  if ([part isEqualToString:@"window"]) Window();
  else if ([part isEqualToString:@"chats"]) Chats();
  else if ([part isEqualToString:@"pages"]) Browsed(), Kept();
  else Say(NO, [@"no part of this walk is named " stringByAppendingString:part]);
  Line(@"done");
}

// away.h keeps every window of this app in a Space nobody comes to. This asks the window server itself, 50 times a second
// from the first moment, whether that is so: one that is among what the displays show ends the run, saying which and where.
static void Watch(void) {
  NSCountedSet* clear = [NSCountedSet set];
  for (int pid = getpid();; Wait(0.02)) @autoreleasepool {
    NSArray* there = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
    CGDirectDisplayID ids[16];
    uint32_t n = 0;
    CGGetActiveDisplayList(16, ids, &n);
    for (NSDictionary* w in there) {
      CGRect at = CGRectNull;
      if ([w[(id)kCGWindowOwnerPID] intValue] != pid) continue;
      // One made as it is ordered in is there for a moment, clear, on its way to that Space.
      if ([w[(id)kCGWindowAlpha] doubleValue] <= 0) { [clear addObject:w[(id)kCGWindowNumber]]; if ([clear countForObject:w[(id)kCGWindowNumber]] < 5) continue; }
      CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)w[(id)kCGWindowBounds], &at);
      BOOL seen = NO;
      for (uint32_t i = 0; i < n; i++) seen = seen || CGRectIntersectsRect(at, CGDisplayBounds(ids[i]));
      if (!seen) continue;
      On(^{
        NSWindow* own = [NSApp windowWithWindowNumber:[w[(id)kCGWindowNumber] integerValue]];
        own.alphaValue = 0;
        [own orderOut:nil];
        Say(NO, [NSString stringWithFormat:@"a window is on a display, and the run ends: %@ '%@' at %@ on layer %@, by its own count at %@, the app's window at %@", own.class,
                 own.title, NSStringFromRect(at), w[(id)kCGWindowLayer], NSStringFromRect(own.frame), NSStringFromRect(gWindow.frame)]);
      });
      _exit(70);
    }
  }
}

__attribute__((constructor)) static void Start(void) {
  const char* dir = getenv("DRIVE_DIR");
  if (!dir || !([NSBundle.mainBundle.bundleIdentifier isEqualToString:@"computer.intra.app"] || [NSBundle.mainBundle.bundleIdentifier isEqualToString:@"computer.intra.app.preview"])) return;
  gDir = @(dir);
  gOut = fopen([gDir stringByAppendingString:@"/frame.log"].fileSystemRepresentation, "wx");
  if (!gOut) return;
  [NSThread detachNewThreadWithBlock:^{ Watch(); }];
  [NSThread detachNewThreadWithBlock:^{ Go(); }];
}
