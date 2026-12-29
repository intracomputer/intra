// The window's own chords (shell.Window.key), before the page and Chromium's menus: Cmd or Ctrl held.
#import "host.h"

@implementation IntraView (Chords)

- (BOOL)takesChord:(NSEvent*)e {
  NSEventModifierFlags f = e.modifierFlags;
  if (!self.shell || !(f & (NSEventModifierFlagCommand | NSEventModifierFlagControl))) return NO;
  NSString* bare = [e charactersByApplyingModifiers:0];
  if (!bare.length) return NO;
  int32_t key = [bare characterAtIndex:0];
  // The layout has codes of its own for the arrows, Delete and the page keys, which are not the ones AppKit names them by.
  if (((key < 0x20 && key != '\t' && key != '\r' && key != 0x1b) || key == 0x7f) && e.charactersIgnoringModifiers.length)
    key = [e.charactersIgnoringModifiers characterAtIndex:0];
  uint32_t mods = (f & NSEventModifierFlagCommand ? 1 : 0) | (f & NSEventModifierFlagShift ? 2 : 0) |
                  (f & NSEventModifierFlagOption ? 4 : 0) | (f & NSEventModifierFlagControl ? 8 : 0);
  BOOL again = e.isARepeat;
  if (!shell_chord(self.shell, key, mods, again, false)) return NO;
  if (again && self.offScreen) return YES;
  uint64_t shell = self.shell;
  [self runs:^{ shell_chord(shell, key, mods, again, true); }];
  return YES;
}

- (void)picksItem:(NSInteger)tag {
  uint64_t shell = self.shell;
  [self runs:^{ shell_menu(shell, tag, true); }];
}

- (void)runs:(void (^)(void))act {
  __weak IntraView* weak = self;
  void (^run)(void) = ^{
    IntraView* v = weak;
    if (!v || !v.shell) return;
    act();
    [v step];
  };
  if (self.offScreen) [self leaveFullScreenThen:run];
  else run();
}

// Pressed over a page in full screen: the page leaves it first, then the chord runs where the person sees it.
- (void)leaveFullScreenThen:(void (^)(void))act {
  double now = NSProcessInfo.processInfo.systemUptime;
  BOOL leaving = self.onReturn && now - self.leftAt < 3;
  self.onReturn = act;
  if (leaving) return;
  self.leftAt = now;
  NSMenuItem* item = [[NSMenuItem alloc] initWithTitle:@"" action:NSSelectorFromString(@"commandDispatch:") keyEquivalent:@""];
  item.tag = 34030;  // IDC_FULLSCREEN: Chromium's own toggle, which also ends a page's full screen
  [NSApp sendAction:item.action to:self.window from:item];
}

- (void)backFromFullScreen {
  void (^act)(void) = self.onReturn;
  self.onReturn = nil;
  if (act && NSProcessInfo.processInfo.systemUptime - self.leftAt < 3) dispatch_async(dispatch_get_main_queue(), act);
}
@end
