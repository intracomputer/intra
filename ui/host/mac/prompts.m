// What a page asks, in bubbles of Chromium's that hang from the middle of its upper edge: a permission, to save a password. Chromium
// hides one with its tab alone, and with a chat in front the tab is still the one in front there. The page's place has no size then,
// so the bubble hung half outside the window, over the sidebar (2026-12-26). Here it waits instead: the window doesn't take it in until
// its page shows. That is a state Chromium has itself, for a window on another Space. The question stays asked, nobody answers it here,
// and which are still to be shown is Chromium's to say, as one of another tab or a closed one is gone by then.
#import <objc/message.h>
#import <objc/runtime.h>

#import "host.h"

// How far its upper edge is from the page's, for a bubble that hangs from a page.
static char kDrop;
static char kTab;  // whose page that is
static const CGFloat kNear = 24;
static IMP gAddChild;

@interface NSObject (ViewsNSWindowDelegate)
- (void)onActiveSpaceChanged:(NSNotification*)n;  // Chromium's (views_nswindow_delegate.mm): takes in the children that want to be shown
@end

@interface IntraView (PromptsOwn)
- (NSRect)onScreen:(NSRect)part;
@end

// The page it hangs from the middle of, of those that show, or NULL.
static const IntraPlace* Under(NSView* root, IntraView* v, NSRect at) {
  for (NSView* one in root.subviews) {
    if (one == v || one == v.glass || one.hidden) continue;
    NSRect page = [v convertRect:one.bounds fromView:one], there = [v onScreen:page];
    const IntraPlace* place = NSIsEmptyRect(page) ? NULL : [v placeWith:page];
    if (place && fabs(NSMidX(at) - NSMidX(there)) <= 1.5 && fabs(NSMaxY(at) - NSMaxY(there)) <= kNear) return place;
    if ((place = Under(one, v, at))) return place;
  }
  return NULL;
}

@implementation IntraView (Prompts)
- (BOOL)pageShows { return self.offScreen || !NSIsEmptyRect(self.hole); }

// With no page Chromium has it in the window's upper left corner, sometimes as wide as it was. What hangs from a button of ours
// hangs lower.
- (BOOL)hangs:(NSWindow*)bubble {
  if (objc_getAssociatedObject(bubble, &kDrop)) return YES;
  if (self.offScreen || bubble.sheetParent) return NO;
  BOOL none = NSIsEmptyRect(self.hole);
  NSRect at = bubble.frame;
  const IntraPlace* place = none ? NULL : Under(self.superview, self, at);
  NSRect page = [self onScreen:place ? place->rect : self.bounds];
  if (none ? fabs(NSMaxY(at) - NSMaxY(page)) > kNear : !place) return NO;
  if (place) objc_setAssociatedObject(bubble, &kTab, @(place->tab), OBJC_ASSOCIATION_RETAIN);
  objc_setAssociatedObject(bubble, &kDrop, @(NSMaxY(at) - NSMaxY(page)), OBJC_ASSOCIATION_RETAIN);
  return YES;
}

// Under the middle of the page as it is now, and inside the window: a page can be narrower than what it asks. One that hangs from the
// page's edge already stays under the half of it that asks.
- (void)hang:(NSWindow*)bubble {
  if (self.offScreen) return;
  NSNumber* tab = objc_getAssociatedObject(bubble, &kTab);
  NSRect page = [self onScreen:tab ? [self holeOf:tab.intValue] : self.hole], all = self.window.frame, at = bubble.frame;
  CGFloat y = NSMaxY(page) + [objc_getAssociatedObject(bubble, &kDrop) doubleValue] - at.size.height;
  BOOL there = fabs(at.origin.y - y) < 1 && NSMidX(at) > NSMinX(page) && NSMidX(at) < NSMaxX(page);
  CGFloat x = MAX(NSMinX(all), MIN(there ? NSMinX(at) : NSMidX(page) - at.size.width / 2, NSMaxX(all) - at.size.width));
  NSPoint to = NSMakePoint(round(x), round(y));
  if (!NSEqualPoints(to, at.origin)) [bubble setFrameOrigin:to];
}

- (void)settlePrompt:(NSWindow*)one {
  if (self.pageShows) {
    if (objc_getAssociatedObject(one, &kDrop)) [self hang:one];
  } else if ([self hangs:one]) {
    BOOL keys = one.isKeyWindow;
    [one orderOut:nil];
    if (keys) [self.window makeKeyWindow];
  }
}

- (void)settlePrompts {
  NSWindow* window = self.window;
  for (NSWindow* one in window.childWindows.copy) [self settlePrompt:one];
  if (self.pageShows && [(id)window.delegate respondsToSelector:@selector(onActiveSpaceChanged:)]) [(id)window.delegate onActiveSpaceChanged:nil];
}

// Chromium moves one with its page, and one that grows or shrinks back to where it was asked for.
- (void)promptMoved:(NSNotification*)n {
  if (self.shell && [n.object parentWindow] == self.window) [self settlePrompt:n.object];
}

- (void)watchPrompts {
  for (NSNotificationName name in @[ NSWindowDidMoveNotification, NSWindowDidResizeNotification ])
    [NSNotificationCenter.defaultCenter addObserver:self selector:@selector(promptMoved:) name:name object:nil];
}
@end

@implementation IntraView (PromptsOwn)
- (NSRect)onScreen:(NSRect)part { return [self.window convertRectToScreen:[self convertRect:part toView:nil]]; }
@end

static void AddChild(NSWindow* self, SEL sel, NSWindow* child, NSWindowOrderingMode place) {
  IntraView* v = IntraViewIn(self);
  if (v.shell && [v hangs:child]) {
    if (!v.pageShows) return;
    [v hang:child];
  }
  ((void (*)(id, SEL, NSWindow*, NSWindowOrderingMode))gAddChild)(self, sel, child, place);
}
void IntraWatchPrompts(Class window) { gAddChild = IntraHook(window, @selector(addChildWindow:ordered:), (IMP)AddChild); }
