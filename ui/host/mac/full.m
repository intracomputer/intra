// Full screen. macOS keeps the window's three buttons away there and brings them in with the menu bar when the pointer
// rests at the top edge. Ours takes their room while they are away, and gives it back while they show.

#import "host.h"

static const CGFloat kReach = 60;  // the pointer this near the top may bring them in
static double Now(void) { return NSProcessInfo.processInfo.systemUptime; }

@implementation IntraView (Full)
- (void)watchFull {
  NSNotificationCenter* told = NSNotificationCenter.defaultCenter;
  // The room is taken as the buttons leave, and given back before they return.
  for (NSNotificationName name in @[ NSWindowWillEnterFullScreenNotification, NSWindowDidEnterFullScreenNotification ])
    [told addObserver:self selector:@selector(fills:) name:name object:self.window];
  for (NSNotificationName name in @[ NSWindowWillExitFullScreenNotification, NSWindowDidExitFullScreenNotification ])
    [told addObserver:self selector:@selector(leaves:) name:name object:self.window];
  if (self.window.styleMask & NSWindowStyleMaskFullScreen) [self fills:nil];
}

- (void)fills:(NSNotification*)n {
  if (!self.shell) return;
  [self forgetEdge];
  self.edge = [[NSTrackingArea alloc] initWithRect:NSMakeRect(0, 0, self.bounds.size.width, kReach)
                                           options:NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways owner:self userInfo:nil];
  [self addTrackingArea:self.edge];
  [self room:NO];
}

- (void)leaves:(NSNotification*)n {
  [self forgetEdge];
  [self room:YES];
}

- (void)forgetEdge {
  if (self.edge) [self removeTrackingArea:self.edge];
  self.edge = nil;
  self.near = NO;
}

- (void)room:(BOOL)buttons {
  if (!self.shell) return;
  shell_full(self.shell, !buttons);
  [self step];
}

- (void)mouseEntered:(NSEvent*)e { [self nears:YES]; }
- (void)mouseExited:(NSEvent*)e { [self nears:NO]; }
- (void)nears:(BOOL)near {
  self.near = near;
  self.until = Now() + 1;
  if (!self.asking) [self ask];
}

// Nothing tells of the menu bar coming in, so it is asked while the pointer is near the top, and until the buttons are gone.
- (void)ask {
  self.asking = NO;
  if (!self.edge || !self.shell) return;
  BOOL show = self.buttonsShow;
  [self room:show];
  if (!show && !self.near && Now() > self.until) return;
  self.asking = YES;
  __weak IntraView* weak = self;
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 50 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{ [weak ask]; });
}

// In full screen the title bar is in a window of macOS's own, whose content knows how far it has come in.
- (BOOL)buttonsShow {
  NSButton* close = [self.window standardWindowButton:NSWindowCloseButton];
  if (!close.window.isVisible || close.window.alphaValue < 0.5 || close.isHiddenOrHasHiddenAncestor) return NO;
  for (NSView* v = close.superview; v; v = v.superview)
    if ([v respondsToSelector:NSSelectorFromString(@"revealProgress")] && [[v valueForKey:@"revealProgress"] doubleValue] < 0.01) return NO;
  return NSContainsRect(self.window.frame, [close.window convertRectToScreen:[close convertRect:close.bounds toView:nil]]);
}
@end
