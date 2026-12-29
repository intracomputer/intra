// This Mac's keyboard, for a window in our own process: a key goes to it with all that a real one carries, and by the way AppKit
// hands one over. Nothing here goes through the system, and nothing puts text in a field: a letter is pressed, one with an accent
// by its dead key and then its letter. drive.m (the whole app) and window.m (the window alone) both press keys with it.
//
// Space, Command C and every accent were dead for a person while each test passed, for the tests put the text in (2026-12-24).
//
// The caller turns the run loop. The only thing kept between two calls is what the keyboard's layout says. Main thread only.
// It needs -framework Carbon.

#pragma once
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>

// One press: the key's code, and the modifiers held with it (NSEventModifierFlags, which begin above the codes).
typedef unsigned long KbStroke;
static inline unsigned short KbCode(KbStroke s) { return s & 0xffff; }
static inline NSEventModifierFlags KbHeld(KbStroke s) { return s & NSEventModifierFlagDeviceIndependentFlagsMask; }

// Who took a key: the window as a chord, the menu bar, or nobody before it was sent on to whoever has the focus.
typedef enum { KbByWindow, KbByMenu, KbSent } KbTook;

// ---- the keys that are not letters ----

// What AppKit says of each, whatever the layout. `fn` is a key a laptop has under Fn, or an arrow: it always carries Function.
typedef struct { const char* names; unsigned short code; unichar says; BOOL fn; } KbKey;
static const KbKey kKbKeys[] = {
  {"enter return", kVK_Return, '\r', NO}, {"tab", kVK_Tab, '\t', NO}, {"space", kVK_Space, ' ', NO},
  {"esc escape", kVK_Escape, 0x1b, NO}, {"delete backspace", kVK_Delete, 0x7f, NO},
  {"forwarddelete", kVK_ForwardDelete, NSDeleteFunctionKey, YES},
  {"left", kVK_LeftArrow, NSLeftArrowFunctionKey, YES}, {"right", kVK_RightArrow, NSRightArrowFunctionKey, YES},
  {"down", kVK_DownArrow, NSDownArrowFunctionKey, YES}, {"up", kVK_UpArrow, NSUpArrowFunctionKey, YES},
  {"home", kVK_Home, NSHomeFunctionKey, YES}, {"end", kVK_End, NSEndFunctionKey, YES},
  {"pageup", kVK_PageUp, NSPageUpFunctionKey, YES}, {"pagedown", kVK_PageDown, NSPageDownFunctionKey, YES},
  {"f1", kVK_F1, NSF1FunctionKey, YES}, {"f2", kVK_F2, NSF2FunctionKey, YES}, {"f3", kVK_F3, NSF3FunctionKey, YES},
  {"f4", kVK_F4, NSF4FunctionKey, YES}, {"f5", kVK_F5, NSF5FunctionKey, YES}, {"f6", kVK_F6, NSF6FunctionKey, YES},
  {"f7", kVK_F7, NSF7FunctionKey, YES}, {"f8", kVK_F8, NSF8FunctionKey, YES}, {"f9", kVK_F9, NSF9FunctionKey, YES},
  {"f10", kVK_F10, NSF10FunctionKey, YES}, {"f11", kVK_F11, NSF11FunctionKey, YES}, {"f12", kVK_F12, NSF12FunctionKey, YES},
};
static inline const KbKey* KbOther(unsigned short code) {
  for (size_t i = 0; i < sizeof kKbKeys / sizeof *kKbKeys; i++) if (kKbKeys[i].code == code) return &kKbKeys[i];
  return NULL;
}
static inline BOOL KbIsArrow(unsigned short code) { return code >= kVK_LeftArrow && code <= kVK_UpArrow; }

// ---- the layout ----

// What the key gives with those modifiers held, after the dead key `*dead` (0: none). A dead key gives nothing and sets `*dead`.
static inline NSString* KbGives(unsigned short code, NSEventModifierFlags held, UInt32* dead) {
  static NSData* layout;
  if (!layout) {
    TISInputSourceRef source = TISCopyCurrentKeyboardLayoutInputSource();
    CFDataRef data = source ? TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData) : NULL;
    layout = data ? [NSData dataWithData:(__bridge NSData*)data] : [NSData data];
    if (source) CFRelease(source);
  }
  if (!layout.length) return @"";
  UInt32 with = ((held & NSEventModifierFlagShift ? shiftKey : 0) | (held & NSEventModifierFlagOption ? optionKey : 0) |
                 (held & NSEventModifierFlagControl ? controlKey : 0) | (held & NSEventModifierFlagCommand ? cmdKey : 0)) >> 8;
  UniChar out[4];
  UniCharCount n = 0;
  if (UCKeyTranslate(layout.bytes, code, kUCKeyActionDown, with, LMGetKbdType(), 0, dead, 4, &n, out) != noErr) return @"";
  *dead &= 0xffff;  // above that it says which accent was just used, and none waits
  return [NSString stringWithCharacters:out length:n];
}

// Every character this keyboard has, and the presses that type it: one, or a dead key and another. The number pad's keys are
// left out: a laptop has none.
static inline NSDictionary<NSString*, NSArray<NSNumber*>*>* KbAll(void) {
  static NSMutableDictionary* all;
  if (all) return all;
  all = [NSMutableDictionary dictionary];
  const NSEventModifierFlags with[] = {0, NSEventModifierFlagShift, NSEventModifierFlagOption, NSEventModifierFlagOption | NSEventModifierFlagShift};
  BOOL (^typed)(NSString*) = ^BOOL(NSString* c) {
    unichar u = c.length == 1 ? [c characterAtIndex:0] : 0;
    return u >= 0x20 && u != 0x7f && !(u >= 0xf700 && u <= 0xf8ff);
  };
  BOOL (^pad)(unsigned short) = ^BOOL(unsigned short code) { return code >= kVK_ANSI_KeypadDecimal && code <= kVK_ANSI_Keypad9; };
  NSMutableArray<NSArray<NSNumber*>*>* accents = [NSMutableArray array];  // a dead key, and what it leaves waiting
  for (int m = 0; m < 4; m++)
    for (unsigned short code = 0; code < 128; code++) {
      if (pad(code) || (KbOther(code) && code != kVK_Space)) continue;
      UInt32 dead = 0;
      NSString* c = KbGives(code, with[m], &dead);
      if (dead) [accents addObject:@[ @(with[m] | code), @(dead) ]];
      else if (typed(c) && !all[c]) all[c] = @[ @(with[m] | code) ];
    }
  for (NSArray<NSNumber*>* accent in accents)
    for (int m = 0; m < 2; m++)
      for (unsigned short code = 0; code < 128; code++) {
        if (pad(code) || (KbOther(code) && code != kVK_Space)) continue;
        UInt32 dead = accent[1].unsignedIntValue;
        NSString* c = KbGives(code, with[m], &dead);
        if (!dead && typed(c) && !all[c]) all[c] = @[ accent[0], @(with[m] | code) ];
      }
  return all;
}

// The presses that type one character, nil when this keyboard has none for it (an emoji, another alphabet): that is pasted.
static inline NSArray<NSNumber*>* KbStrokes(NSString* character) {
  return KbAll()[character.precomposedStringWithCanonicalMapping];
}

// The key of a name ("enter", "f5") or of a character. NO when there is none, or when it takes two presses. Never another key in
// its place: a Command comma was once sent with the code of A.
static inline BOOL KbNamed(NSString* name, unsigned short* code, NSEventModifierFlags* held) {
  *held = 0;
  unichar only = name.length == 1 ? [name characterAtIndex:0] : 0;
  for (size_t i = 0; i < sizeof kKbKeys / sizeof *kKbKeys; i++) {
    BOOL named = only ? only == kKbKeys[i].says : [[@(kKbKeys[i].names) componentsSeparatedByString:@" "] containsObject:name.lowercaseString];
    if (named) { *code = kKbKeys[i].code; return YES; }
  }
  NSArray<NSNumber*>* strokes = KbStrokes(name);
  if (strokes.count != 1) return NO;
  *code = KbCode(strokes[0].unsignedLongValue);
  *held = KbHeld(strokes[0].unsignedLongValue);
  return YES;
}

// ---- the events ----

// The flags as the keyboard sends them. Every key has the lowest bit of the device's part, so "no modifiers at all" is never 0 for a
// person; an arrow is of the number pad too; and each modifier says that it is the left one.
static inline NSEventModifierFlags KbFlags(unsigned short code, NSEventModifierFlags held) {
  NSEventModifierFlags f = held | 0x100;
  if (held & NSEventModifierFlagControl) f |= 0x1;
  if (held & NSEventModifierFlagShift) f |= 0x2;
  if (held & NSEventModifierFlagCommand) f |= 0x8;
  if (held & NSEventModifierFlagOption) f |= 0x20;
  const KbKey* other = KbOther(code);
  if (other && other->fn) f |= NSEventModifierFlagFunction;
  if (KbIsArrow(code)) f |= NSEventModifierFlagNumericPad;
  return f;
}

// One made as the keyboard's own, which has no window. AppKit puts a letter and the accent before it together in these alone: of
// the other kind it writes the "" of the dead key, and the letter comes bare.
static inline NSEvent* KbOwn(NSEventType type, NSEventModifierFlags held, unsigned short code, BOOL repeat) {
  CGEventSourceRef alone = CGEventSourceCreate(kCGEventSourceStatePrivate);  // none of the keys the person is holding
  CGEventRef own = CGEventCreateKeyboardEvent(alone, code, type == NSEventTypeKeyDown);
  CGEventSetFlags(own, (CGEventFlags)KbFlags(code, held));
  CGEventSetIntegerValueField(own, kCGKeyboardEventAutorepeat, repeat);
  NSEvent* e = [NSEvent eventWithCGEvent:own];
  CFRelease(own);
  CFRelease(alone);
  return e;
}

static inline NSEvent* KbEvent(NSWindow* window, NSEventType type, NSEventModifierFlags held, unsigned short code, BOOL repeat) {
  NSString *says, *plain;
  const KbKey* other = KbOther(code);
  if (type == NSEventTypeFlagsChanged) says = plain = @"";
  else if (other && code != kVK_Space) {
    unichar c = code == kVK_Tab && (held & NSEventModifierFlagShift) ? NSBackTabCharacter : other->says;
    says = plain = [NSString stringWithCharacters:&c length:1];
  } else {
    // Control C says U+0003, and "c" without its modifiers. Shift is the one modifier that still counts there: Command Shift Z is
    // "Z", which is how the menu tells Redo from Undo. A dead key says nothing yet.
    static UInt32 waits;  // the accent of the last key that went down
    UInt32 dead = 0, none = 0;
    says = KbGives(code, held, &dead);
    BOOL accent = dead || waits;
    if (type == NSEventTypeKeyDown) waits = dead;
    if (accent) return KbOwn(type, held, code, repeat);
    plain = KbGives(code, held & NSEventModifierFlagShift, &none);
    if (none) plain = KbGives(kVK_Space, 0, &none);  // the accent by itself
  }
  return [NSEvent keyEventWithType:type location:NSZeroPoint modifierFlags:KbFlags(code, held) timestamp:NSProcessInfo.processInfo.systemUptime
                      windowNumber:window.windowNumber context:nil characters:says charactersIgnoringModifiers:plain isARepeat:repeat keyCode:code];
}

// ---- handing one over ----

// A window that is never really the key one has no input context on, and then a dead key waits for nothing. The one a person types
// in has: that of whoever has the focus.
static inline void KbListen(NSWindow* window) {
  id to = window.firstResponder;
  NSTextInputContext* context = [to respondsToSelector:@selector(inputContext)] ? [to inputContext] : nil;
  if (context && NSTextInputContext.currentInputContext != context) [context activate];
}

// The key goes down, again and again when `repeat` says so. A chord, and Escape, is offered to the window, then to the menu bar, and
// then sent; any other key is sent at once. It is spelled out here because NSApp asks only the window of an active app, and ours never is.
static inline KbTook KbDown(NSWindow* window, NSEventModifierFlags held, unsigned short code, BOOL repeat) {
  // A letter held down opens the Mac's panel of accents, a window of another program that no test can keep off the display.
  if (repeat) [NSUserDefaults.standardUserDefaults registerDefaults:@{@"ApplePressAndHoldEnabled" : @NO}];
  KbListen(window);
  NSEvent* e = KbEvent(window, NSEventTypeKeyDown, held, code, repeat);
  if ((held & (NSEventModifierFlagCommand | NSEventModifierFlagControl)) || code == kVK_Escape) {
    if ([window performKeyEquivalent:e]) return KbByWindow;
    if ([NSApp.mainMenu performKeyEquivalent:e]) return KbByMenu;
  }
  [window sendEvent:e];
  return KbSent;
}
static inline void KbUp(NSWindow* window, NSEventModifierFlags held, unsigned short code) {
  [window sendEvent:KbEvent(window, NSEventTypeKeyUp, held, code, NO)];
}

// The modifiers go down one after the other, or up again: whoever has the focus hears of each.
static inline void KbHold(NSWindow* window, NSEventModifierFlags held, BOOL down) {
  const struct { NSEventModifierFlags flag; unsigned short code; } keys[] = {
    {NSEventModifierFlagControl, kVK_Control}, {NSEventModifierFlagOption, kVK_Option}, {NSEventModifierFlagShift, kVK_Shift}, {NSEventModifierFlagCommand, kVK_Command}};
  NSEventModifierFlags now = down ? 0 : held;
  for (int i = 0; i < 4; i++) {
    if (!(held & keys[i].flag)) continue;
    now ^= keys[i].flag;
    [window sendEvent:KbEvent(window, NSEventTypeFlagsChanged, now, keys[i].code, NO)];
  }
}

// One press, as a hand does it: the modifiers down, the key down and up, the modifiers up. Says who took the key as it went down.
static inline KbTook KbPress(NSWindow* window, NSEventModifierFlags held, unsigned short code) {
  KbHold(window, held, YES);
  KbTook took = KbDown(window, held, code, NO);
  KbUp(window, held, code);
  KbHold(window, held, NO);
  return took;
}
