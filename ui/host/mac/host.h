#pragma once
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#include <stdbool.h>
#include <stdint.h>
#include "../shell.h"

// Blood UI's own (ui/blood-ui: mac/ui_abi.h, ui_host_abi_gen.h, ui_inbox.h). Blood lets no package
// include another's headers.
uint64_t blood_mac_embed(void* ns_view, void (*on_event)(void* ctx), void* ctx);
bool blood_mac_at_beat(uint64_t surface);
void* blood_mac_nsview(uint64_t surface);
uint64_t blood_ui_post_event(uint64_t surface, uint64_t kind, uint64_t mods, int64_t a, int64_t b);
uint64_t blood_ui_screenshot(uint64_t surface, const uint8_t* path, uint64_t path_len);
#define UI_INBOX_EV_TICK 1u

// Blood's own: whether the last call into this library ended in a fault, and what that said. The next call wipes both.
int32_t blood_cdylib_last_trap(void);
const char* blood_last_trap_msg(void);

typedef void (*TellFn)(void* ctx, const char* json);

// A tab's page: the slot it is drawn in, the browser's number of the tab, -1 for the active one, where it shows in our view's
// points, its corners, and how wide Chromium has it.
typedef struct { uint32_t slot; int tab; NSRect rect; CGFloat round, wide; double born; } IntraPlace;  // born: since when its slot shows

@class IntraView;
// Web pages in our own screens, placed under the glass (pages.m).
@interface IntraPages : NSObject
- (instancetype)initFor:(IntraView*)owner;
// Whether the glass has to be cut again.
- (BOOL)place:(const double*)rows count:(size_t)count from:(uint64_t)shell;
- (void)cut:(CGMutablePathRef)glass height:(CGFloat)tall;
- (NSView*)webAt:(uint32_t)slot;  // nil while nothing of it shows
- (void)close;
@end
// The chat's, which are not ours and reach nothing (webs.m).
@interface IntraWebs : IntraPages
@end
// Code's Preview, which shows only what this Mac serves (sites.m).
@interface IntraSites : IntraPages
@end
// The small apps of MCP servers, which are a stranger's (apps.m).
@interface IntraApps : IntraPages
- (void)tellFrom:(uint64_t)shell;
@end
BOOL IntraIsHere(NSURL* url);

@interface IntraView : NSView <NSDraggingDestination, NSDraggingSource>
@property(nonatomic, readonly, getter=host) uint64_t shell;  // the drive asks for `host`
@property(nonatomic, readonly) uint64_t surface;  // Blood UI's, 0 when closed
@property(nonatomic, readonly) NSView* ours;
@property(nonatomic, readonly) NSRect hole;  // where the page in use shows, empty while none does
- (NSRect)holeOf:(int)tab;                    // where that tab's shows, or the one in use
- (const IntraPlace*)placeWith:(NSRect)r;     // the page that `r` lies in whole, or NULL
- (void)tellPages;                            // Chromium hears where they all go
@property(nonatomic, readonly) NSView* glass;
@property(nonatomic) TellFn tell;
@property(nonatomic) BOOL carrying;  // files are held over ours
@property(nonatomic) BOOL lifting;   // a file of ours is in the hand
@property(nonatomic) NSEvent* held;  // the last of a press that is not let go, which a drag begins from
@property(nonatomic) BOOL moving;  // the window's keys are changing hands
@property(nonatomic) void* tellCtx;
@property(nonatomic, readonly) BOOL offScreen;                // a page in full screen hides us
@property(nonatomic, copy) void (^onReturn)(void);  // a chord to run once that page has left it
@property(nonatomic) double leftAt;                 // when it was told to
- (instancetype)initIn:(NSView*)parent;
- (void)step;
- (BOOL)aim:(const char*)url token:(const char*)token app:(const char*)app;
- (void)tick:(id)link;
- (unsigned)at:(NSPoint)p;
- (void)settleKeys;
- (void)tookKeys:(NSResponder*)r;
- (void)letGo;
- (void)pageTakes:(NSPoint)inWindow;
- (void)pageTyped;
- (void)close;
// full.m: what watches the top edge in full screen, whether the pointer is there, and how long to ask after it
@property(nonatomic) NSTrackingArea* edge;
@property(nonatomic) BOOL near, asking;
@property(nonatomic) NSView* side;  // edge.m
@property(nonatomic) double until;
@property(nonatomic) NSSize fitted;  // size.m: what the window was last made to be
@property(nonatomic) NSRect own;     // and where it was before
@property(nonatomic) BOOL sealed;  // seal.m: this window holds the claim
@end

// While a password field of ours has the keys, macOS hands them to no other app (seal.m).
@interface IntraView (Seal)
- (void)watchSeal;
- (void)settleSeal;
- (BOOL)onDisplay;
- (void)unseal;
@end

@interface IntraView (Chords)
- (BOOL)takesChord:(NSEvent*)e;
// An item of the menu bar was picked, by its tag.
- (void)picksItem:(NSInteger)tag;
- (void)backFromFullScreen;
@end

// edge.m: the left edge, for what is dragged to it
@interface IntraView (Edge)
- (void)placeEdge;
- (void)released:(NSPoint)inWindow;
@end

@interface IntraView (Full)
- (void)watchFull;
@end

// size.m: a small window while the first minutes ask, and the person's own again after them
@interface IntraView (Size)
- (void)fit:(NSSize)size;  // zero: as the person has it
@end

// prompts.m: what a page asks waits until the page shows
@interface IntraView (Prompts)
- (void)watchPrompts;
- (void)settlePrompts;
@end

@interface IntraView (Files)
- (BOOL)serveFiles;  // whether a screen was answered at once
@end

IntraView* IntraViewIn(NSWindow* window);
void IntraWatchKeys(NSWindow* window);
void IntraWatchPrompts(Class window);
IMP IntraHook(Class cls, SEL sel, IMP to);
