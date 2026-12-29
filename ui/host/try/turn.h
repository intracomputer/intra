// The switch between dark and light, as the window server shows it: a part that keeps the old colours, for a frame or for
// ever, is told here. window.m includes it.

#pragma once
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <objc/runtime.h>

// Until when the Mac gives the layer no picture to draw in: it does that by itself when it is busy, or the window is far away.
static double gKept;
static int gAsked, gEmpty;
static IMP gNext;
static id Next(id self, SEL sel) {
  gAsked++;
  id got = nil;
  if (Now() >= gKept) got = ((id (*)(id, SEL))gNext)(self, sel);
  if (!got) gEmpty++;
  return got;
}
static void HoldPictures(void) {
  gNext = method_setImplementation(class_getInstanceMethod(CAMetalLayer.class, @selector(nextDrawable)), (IMP)Next);
}

typedef struct { const char* name; double x, y; } Spot;

// One look at the window: "l" for a spot that is light, "d" for a dark one, "-" for one on its way.
static NSString* Spots(const Spot* at, int n) {
  CGImageRef (*capture)(CGRect, uint32_t, uint32_t, uint32_t) = dlsym(RTLD_DEFAULT, "CGWindowListCreateImage");
  CGImageRef img = capture ? capture(CGRectNull, kCGWindowListOptionIncludingWindow, (uint32_t)gWindow.windowNumber, 1 | 1 << 4) : NULL;
  if (!img) return @"";
  NSBitmapImageRep* rep = [[NSBitmapImageRep alloc] initWithCGImage:img];
  CGImageRelease(img);
  double scale = rep.pixelsWide / gWindow.frame.size.width;
  NSMutableString* out = [NSMutableString string];
  for (int i = 0; i < n; i++) {
    NSColor* c = [rep colorAtX:at[i].x * scale y:at[i].y * scale];
    double bright = (c.redComponent + c.greenComponent + c.blueComponent) / 3;
    [out appendString:bright > 0.7 ? @"l" : bright < 0.3 ? @"d" : @"-"];
  }
  return out;
}

// Chooses `mode` at the hub and touches nothing else. Every spot has to be of that mode in the end, and all of them in the
// same picture. `kept`: for so many seconds the Mac
// gives no picture on the way.
static void Turn(NSString* screen, NSString* mode, const Spot* at, int n, double kept) {
  NSMutableArray<NSString*>* looks = [NSMutableArray arrayWithObject:Spots(at, n)];
  int asked = gAsked, empty = gEmpty;
  double from = Now();
  __block double changed = 0;
  NSTimer* look = [NSTimer timerWithTimeInterval:0.004 repeats:YES block:^(NSTimer* t) {
    NSString* now = Spots(at, n);
    if ([now isEqualToString:looks.lastObject]) return;
    [looks addObject:now];
    changed = Now() - from;
  }];
  [NSRunLoop.currentRunLoop addTimer:look forMode:NSRunLoopCommonModes];
  gKept = Now() + kept;
  BOOL took = Choose(mode);
  Wait(0.4);
  [look invalidate];
  NSString* want = [@"" stringByPaddingToLength:n withString:[mode substringToIndex:1] startingAtIndex:0];
  NSMutableString* names = [NSMutableString string];
  for (int i = 0; i < n; i++) [names appendFormat:@"%s%s", i ? ", " : "", at[i].name];
  Say(took && [looks.lastObject isEqualToString:want] && looks.count <= 2,
      [NSString stringWithFormat:@"%@ turns %@ in one picture%@ (%@): %@ after %.0f ms, %d of %d pictures not given", screen, mode, kept ? @" though the Mac kept some back" : @"", names,
          [looks componentsJoinedByString:@" > "], changed * 1000, gEmpty - empty, gAsked - asked]);
}

static void Turns(NSString* screen, NSString* dir, const Spot* at, int n) {
  for (int i = 0; i < 4; i++) Turn(screen, i % 2 ? @"dark" : @"light", at, n, i / 2 * 0.3);
  Colours([dir stringByAppendingFormat:@"/turn-%@.png", screen]);
}

// The four screens a person switches on.
static void TurnsAll(NSString* dir) {
  NSPoint p;
  for (double from = Now(); ![Spoken() containsString:@"Hacker News"] && Now() - from < 5;) Wait(0.05);
  Wait(1);
  Turns(@"browser", dir, (Spot[]){{"edge", 3, 400}, {"sidebar", 12, 300}, {"frame", 1197, 400}}, 3);
  Chord(@"2", NSEventModifierFlagControl);
  if (Middle(@"Paint the tide page", &p)) Press(p.x, p.y);
  Wait(0.5);
  Turns(@"chat", dir, (Spot[]){{"edge", 3, 400}, {"sidebar", 12, 300}, {"chat", 330, 500}}, 3);
  Chord(@",", NSEventModifierFlagCommand);
  if (Middle(@"Providers", &p)) Press(p.x, p.y);
  Wait(0.5);
  Turns(@"settings", dir, (Spot[]){{"edge", 3, 400}, {"sidebar", 12, 300}, {"pane", 330, 700}}, 3);
  Key(@"escape");
  Chord(@"1", NSEventModifierFlagControl);
}
