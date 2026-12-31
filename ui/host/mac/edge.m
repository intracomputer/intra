// The sidebar, or the window's left edge while it is closed, for a link dragged there from a page or another app: the pointer is
// not heard then, so this says where it is. The closed sidebar comes as it does for the pointer (ui/kit/edge_panel.blood), its
// lists open a place for the link, and it is let go there. It takes no press.
#import "host.h"

@interface IntraEdge : NSView <NSDraggingDestination>
@property(nonatomic, weak) IntraView* owner;
@end

@implementation IntraEdge
- (NSView*)hitTest:(NSPoint)p { return nil; }
- (BOOL)wantsPeriodicDraggingUpdates { return NO; }
// Its address, and what it is called when the one it comes from says so. Nothing of what is not a page: a file, a script.
static NSData* Link(NSPasteboard* board) {
  NSURL* url = [NSURL URLFromPasteboard:board];
  if (![@[ @"http", @"https" ] containsObject:url.scheme.lowercaseString ?: @""]) return nil;
  NSString* name = [[board stringForType:@"public.url-name"] componentsSeparatedByCharactersInSet:NSCharacterSet.newlineCharacterSet].firstObject;
  return [[NSString stringWithFormat:@"%@\n%@", url.absoluteString, name ?: @""] dataUsingEncoding:NSUTF8StringEncoding];
}
- (BOOL)tell:(id<NSDraggingInfo>)d over:(BOOL)over {
  IntraView* v = self.owner;
  if (!v.shell) return NO;
  NSPoint p = d ? [v convertPoint:d.draggingLocation fromView:nil] : NSZeroPoint;
  NSData* link = over && !v.offScreen ? Link(d.draggingPasteboard) : nil;
  BOOL takes = shell_carried(v.shell, p.x, p.y, link != nil, link.bytes, link.length);
  [v step];
  return takes;
}
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)d { return [self draggingUpdated:d]; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)d {
  if (![self tell:d over:YES]) return NSDragOperationNone;
  NSDragOperation can = d.draggingSourceOperationMask;
  return can & NSDragOperationLink ? NSDragOperationLink : can & NSDragOperationCopy;
}
- (BOOL)performDragOperation:(id<NSDraggingInfo>)d {
  IntraView* v = self.owner;
  BOOL took = v.shell && [self tell:d over:YES] && shell_let_in(v.shell);
  [v step];
  return took;
}
- (void)draggingExited:(id<NSDraggingInfo>)d { [self tell:d over:NO]; }
- (void)draggingEnded:(id<NSDraggingInfo>)d { [self tell:d over:NO]; }
@end

@implementation IntraView (Edge)
// As wide as the shell wants it now: never over the page, which takes its own drops.
- (void)placeEdge {
  CGFloat wide = self.shell ? shell_edge(self.shell) : 0;
  IntraEdge* side = (IntraEdge*)self.side;
  if (!side) {
    if (!wide) return;
    side = [[IntraEdge alloc] initWithFrame:NSZeroRect];
    side.owner = self;
    [side registerForDraggedTypes:@[ NSPasteboardTypeURL ]];
    self.side = side;
    [self addSubview:side];
  }
  side.hidden = !wide;
  NSRect at = NSMakeRect(0, 0, wide, self.bounds.size.height);
  if (!NSEqualRects(side.frame, at)) side.frame = at;
}

// A press that began in the page is let go: `mouseMoved:` was not sent meanwhile.
- (void)released:(NSPoint)inWindow {
  if (!self.shell || self.offScreen) return;
  NSPoint p = [self convertPoint:inWindow fromView:nil];
  if (shell_released(self.shell, p.x, p.y)) [self step];
}
@end
