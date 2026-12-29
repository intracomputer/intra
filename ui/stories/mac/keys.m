// A window that is never ordered in, with the view of a story's keys in it: what the keyboard sends goes to it as in the app, through
// AppKit and the input method (keyboard.h), and the story reads what came of it.
#include "keyboard.h"
#include "../../blood-ui/mac/ui_abi.h"
#import <objc/runtime.h>

static uint64_t gHost;
static NSWindow* gWindow;
static NSView* gView;
static NSPasteboard* gBoard;  // the person's own is never read nor written

static NSPasteboard* OwnBoard(id self, SEL sel) { return gBoard; }
static void Heard(void* ctx) {}  // the story asks by itself

// The handle its view is known by (blood_mac_embed): the same one each time. 0 when there is none.
uint64_t stories_keys_open(void) {
  if (gWindow) return gHost;
  [NSApplication sharedApplication];
  [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
  gBoard = [NSPasteboard pasteboardWithUniqueName];
  method_setImplementation(class_getClassMethod(NSPasteboard.class, @selector(generalPasteboard)), (IMP)OwnBoard);
  gWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 1200, 800) styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:YES];
  gWindow.releasedWhenClosed = NO;
  gHost = blood_mac_embed((__bridge void*)gWindow.contentView, Heard, NULL);
  gView = gWindow.contentView.subviews.firstObject;
  return gHost;
}

// A story begins: the window is as large as its own, the view has the keys, and no accent waits for its letter.
void stories_keys_begin(uint32_t w, uint32_t h) {
  [gWindow setContentSize:NSMakeSize(w, h)];
  [gWindow makeFirstResponder:gView];
  [gView.inputContext discardMarkedText];
}

// One press of a named key or of a character, an accent by its dead key, the way a hand does it; held for `times` when that is more
// than one. `held` is as in HostEvent: 1 Command, 2 Shift, 4 Option, 8 Control. 0 when this keyboard can't type it.
uint32_t stories_keys_press(const char* name, size_t len, uint32_t held, uint32_t times) {
  @autoreleasepool {
    NSString* what = [[NSString alloc] initWithBytes:name length:len encoding:NSUTF8StringEncoding];
    NSEventModifierFlags with = (held & 1 ? NSEventModifierFlagCommand : 0) | (held & 2 ? NSEventModifierFlagShift : 0) |
                                (held & 4 ? NSEventModifierFlagOption : 0) | (held & 8 ? NSEventModifierFlagControl : 0);
    unsigned short code;
    NSEventModifierFlags own;
    if (!KbNamed(what, &code, &own)) {
      NSArray<NSNumber*>* strokes = KbStrokes(what);
      for (NSNumber* s in strokes) KbPress(gWindow, KbHeld(s.unsignedLongValue), KbCode(s.unsignedLongValue));
      return strokes.count > 0;
    }
    if (times < 2) { KbPress(gWindow, own | with, code); return 1; }
    for (uint32_t i = 0; i < times; i++) KbDown(gWindow, own | with, code, i > 0);
    KbUp(gWindow, own | with, code);
    return 1;
  }
}
