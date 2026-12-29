// The window's left edge, for a link dragged there from a page or another app: the pointer is not heard then, so this says
// where it is, and the closed sidebar comes as it does for the pointer (ui/kit/edge_panel.blood). It takes no drop and no press.
#import "host.h"

@interface IntraEdge : NSView <NSDraggingDestination>
@property(nonatomic, weak) IntraView* owner;
@end

@implementation IntraEdge
- (NSView*)hitTest:(NSPoint)p { return nil; }
- (BOOL)wantsPeriodicDraggingUpdates { return NO; }
- (void)tell:(id<NSDraggingInfo>)d over:(BOOL)over {
  IntraView* v = self.owner;
  if (!v.shell) return;
  NSPoint p = d ? [v convertPoint:d.draggingLocation fromView:nil] : NSZeroPoint;
  shell_carried(v.shell, p.x, p.y, over && !v.offScreen);
  [v step];
}
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)d { return [self draggingUpdated:d]; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)d {
  [self tell:d over:YES];
  return NSDragOperationNone;
}
- (void)draggingExited:(id<NSDraggingInfo>)d { [self tell:d over:NO]; }
- (void)draggingEnded:(id<NSDraggingInfo>)d { [self tell:d over:NO]; }
@end

@implementation IntraView (Edge)
// As wide as the shell wants it now: nothing while the sidebar is open, so the page takes its own drops there.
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
