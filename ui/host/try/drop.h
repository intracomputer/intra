// Files a hand carries over a window, as macOS tells a view of them: for the plain window (window.m) and the driver in the
// real app (drive.m). Nothing is dragged on the Mac's own screen, and `draggingPasteboard` is one of the test's own.

#pragma once
#import <AppKit/AppKit.h>

@interface Drop : NSObject <NSDraggingInfo>
@property(nonatomic) NSPasteboard* draggingPasteboard;
@property(nonatomic) NSPoint draggingLocation;
@property(nonatomic) NSWindow* draggingDestinationWindow;
@property BOOL animatesToDestination;
@property NSInteger numberOfValidItemsForDrop;
@property NSDraggingFormation draggingFormation;
@end
@implementation Drop
- (NSDragOperation)draggingSourceOperationMask { return NSDragOperationCopy; }
- (NSImage*)draggedImage { return nil; }
- (NSPoint)draggedImageLocation { return _draggingLocation; }
- (id)draggingSource { return nil; }
- (NSInteger)draggingSequenceNumber { return 1; }
- (void)slideDraggedImageTo:(NSPoint)p {}
- (NSSpringLoadingHighlight)springLoadingHighlight { return NSSpringLoadingHighlightNone; }
- (void)resetSpringLoading {}
- (void)enumerateDraggingItemsWithOptions:(NSDraggingItemEnumerationOptions)o forView:(NSView*)v classes:(NSArray*)c
                            searchOptions:(NSDictionary*)s usingBlock:(void (^)(NSDraggingItem*, NSInteger, BOOL*))b {}
@end
