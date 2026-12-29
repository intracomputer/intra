// While a password field of ours has the keys and its window is in front, macOS hands what is typed to no other app
// (EnableSecureEventInput), as it does for its own password fields. The claim stands for the whole Mac, so it is given
// back the moment either ends. One claim a window, taken and given back once.

#import "host.h"
#import <Carbon/Carbon.h>

@implementation IntraView (Seal)

- (void)watchSeal {
  NSNotificationCenter* told = NSNotificationCenter.defaultCenter;
  for (NSNotificationName name in @[ NSWindowDidBecomeKeyNotification, NSWindowDidResignKeyNotification ])
    [told addObserver:self selector:@selector(settleSeal) name:name object:self.window];
  for (NSNotificationName name in @[ NSApplicationDidBecomeActiveNotification, NSApplicationDidResignActiveNotification ])
    [told addObserver:self selector:@selector(settleSeal) name:name object:NSApp];
}

// A window on no display is a test's: it never makes the claim, whatever it says of itself.
- (BOOL)onDisplay { return self.window.screen != nil; }

- (void)settleSeal {
  NSWindow* w = self.window;
  BOOL want = self.shell && self.onDisplay && w.isKeyWindow && NSApp.isActive && !self.offScreen && w.firstResponder == self.ours && shell_private(self.shell);
  if (want != self.sealed) self.sealed = [self seal:want];
}

- (void)unseal {
  if (self.sealed) self.sealed = [self seal:NO];
}

// Answers whether the claim is held. The only place that makes it: the try window puts its own here.
- (BOOL)seal:(BOOL)on {
  if (on) return EnableSecureEventInput() == noErr;
  DisableSecureEventInput();
  return NO;
}

@end
