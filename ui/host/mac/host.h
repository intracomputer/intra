#pragma once
#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#include <stdbool.h>
#include <stdint.h>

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

// exports.blood
uint64_t shell_open(uint64_t surface, float w, float h, const uint8_t* fonts, size_t n, bool still, bool night, bool fresh, const uint8_t* root, size_t root_n);
void shell_about(uint64_t shell, const uint8_t* engine, size_t engine_n, const uint8_t* browser, size_t browser_n);
void shell_called(uint64_t shell, const uint8_t* name, size_t n, bool is_private);
void shell_again(uint64_t shell, bool stays);
void shell_dusk(uint64_t shell, bool night);
void shell_bars(uint64_t shell, bool stay);
void shell_unseen(uint64_t shell, bool unseen);
void shell_under(uint64_t shell, bool under);
void shell_full(uint64_t shell, bool full);
void shell_tools(uint64_t shell, float w);
void shell_close(uint64_t shell);
bool shell_aim(uint64_t shell, const uint8_t* url, size_t url_n, const uint8_t* token, size_t token_n, const uint8_t* app, size_t app_n);
int32_t shell_bell(uint64_t shell);
#define SHELL_PAGE 13
double shell_step(uint64_t shell, float* page, size_t n);
bool shell_present(uint64_t shell);
bool shell_moving(uint64_t shell);
uint32_t shell_at(uint64_t shell, float x, float y);
uint32_t shell_keys(uint64_t shell);  // a page's slot, 0 for ours
enum { SHELL_SLOT_PAGE = 1 };         // kit SLOT_PAGE; the other slots are IntraPages'
bool shell_private(uint64_t shell);
bool shell_chord(uint64_t shell, int32_t key, uint32_t mods, bool repeat, bool run);
int64_t shell_menu_key(uint64_t shell, int64_t tag, bool runs, int32_t key, uint32_t mods);
int64_t shell_menu_item(uint32_t at);
int64_t shell_menu_after(int64_t tag);
uint64_t shell_menu_title(int64_t tag, uint8_t* out, size_t n);
bool shell_menu_ours(int64_t tag);
bool shell_menu(uint64_t shell, int64_t tag, bool run);
bool shell_page_pressed(uint64_t shell, float x, float y);
// edge_panel.blood: a link is held over the window, how wide a side is asked about, and a press let go; whether that needs a step.
bool shell_carried(uint64_t shell, float x, float y, bool over, const uint8_t* link, uint64_t n);
bool shell_let_in(uint64_t shell);
float shell_edge(uint64_t shell);
bool shell_released(uint64_t shell, float x, float y);
void shell_page_used(uint64_t shell);
bool shell_tab(uint64_t shell, bool back);
bool shell_let_go(uint64_t shell);
bool shell_pages(uint64_t shell);
uint32_t shell_wants(uint64_t shell);
bool shell_carries(uint64_t shell);
enum { SHELL_WEB_ROW = 15 };  // live.blood WEB_ROW
uint64_t shell_webs(uint64_t shell, double* out, size_t n);
uint64_t shell_web_page(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
void shell_web_says(uint64_t shell, uint32_t slot, double tall);
uint64_t shell_sites(uint64_t shell, double* out, size_t n);
uint64_t shell_site_url(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
enum { SHELL_SITE_ELSEWHERE = 1, SHELL_SITE_SILENT };  // web.blood NoSite
void shell_site_says(uint64_t shell, uint32_t slot, uint32_t what);
void shell_site_went(uint64_t shell, uint32_t slot, const uint8_t* url, size_t n);
uint64_t shell_apps(uint64_t shell, double* out, size_t n);
uint64_t shell_app_page(uint64_t shell, uint32_t slot, uint8_t* out, size_t n);
enum { SHELL_APP_CAME = 1, SHELL_APP_FAILED, SHELL_APP_STOPPED };  // app.blood AppIs
void shell_app_is(uint64_t shell, uint32_t slot, uint32_t what);
// `pressed`: the person just pressed in it. Answers whether that press was used up.
bool shell_app_says(uint64_t shell, uint32_t slot, const uint8_t* json, size_t n, bool pressed);
// What is next to be told to an app, 0 when nothing is. It is taken when `out` has room for it.
uint64_t shell_app_word(uint64_t shell, uint32_t* slot, uint8_t* out, size_t n);
size_t shell_link(uint64_t shell, uint8_t* out, size_t n);
void shell_gives(uint64_t shell, uint32_t what, const uint8_t* json, size_t n);

enum { SHELL_AT_PAGE, SHELL_AT_OURS, SHELL_AT_STRIP };      // live.blood AT_*
enum { SHELL_FILES_NONE, SHELL_FILES_PICK, SHELL_FILES_PASTE, SHELL_FILES_OVER, SHELL_FILES_OUT, SHELL_FILES_DROP, SHELL_FILES_FOLDERS, SHELL_FILES_LINK, SHELL_FILES_SHOW, SHELL_FILES_SAVE, SHELL_FILES_COPY_PICTURE, SHELL_FILES_COPY_FILE, SHELL_FILES_CARRY, SHELL_FILES_TRASH, SHELL_FILES_BACK, SHELL_FILES_FOLDER };  // files.blood

typedef void (*TellFn)(void* ctx, const char* json);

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
@property(nonatomic, readonly) NSRect hole;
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
