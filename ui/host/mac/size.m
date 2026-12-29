// The window's size in the first minutes: small while they ask, then it grows into the person's own. The content follows by itself, as
// under a drag of its corner.

#import "host.h"

static const NSTimeInterval kGrows = 0.56;
static const CGFloat kLeast = 1000;  // a window left narrower than this was left in the middle of the first minutes

@implementation IntraView (Size)
static NSRect Around(NSRect was, NSSize size, NSRect room) {
  size.width = MIN(size.width, room.size.width);
  size.height = MIN(size.height, room.size.height);
  CGFloat x = NSMidX(was) - size.width / 2, y = NSMidY(was) - size.height / 2;
  return NSIntegralRect(NSMakeRect(MAX(room.origin.x, MIN(x, NSMaxX(room) - size.width)), MAX(room.origin.y, MIN(y, NSMaxY(room) - size.height)), size.width, size.height));
}

- (void)fit:(NSSize)size {
  NSWindow* w = self.window;
  if (NSEqualSizes(size, self.fitted) || !w) return;
  BOOL first = NSEqualSizes(self.fitted, NSZeroSize), last = NSEqualSizes(size, NSZeroSize);
  // Chromium gives a window its own place as it shows it: till then nothing is settled, and it is put right again after.
  if (first && last) return;
  if (w.isVisible) self.fitted = size;
  if (w.styleMask & NSWindowStyleMaskFullScreen) return;
  if (first) self.own = w.frame;
  NSRect room = (w.screen ?: NSScreen.mainScreen).visibleFrame, to;
  if (NSIsEmptyRect(room)) room = w.frame;
  if (first) to = Around(room, size, room);
  else if (!last) to = Around(w.frame, size, room);
  else to = self.own.size.width >= kLeast ? self.own : Around(room, NSMakeSize(MIN(room.size.width * 0.86, 1440), MIN(room.size.height * 0.9, 900)), room);
  if (first || NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) {
    [w setFrame:to display:NO];
    return;
  }
  [NSAnimationContext runAnimationGroup:^(NSAnimationContext* c) {
    c.duration = kGrows;
    c.timingFunction = [CAMediaTimingFunction functionWithControlPoints:0.77:0:0.175:1];
    [[w animator] setFrame:to display:YES];
  }];
}
@end
