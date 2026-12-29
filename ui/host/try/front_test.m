// Proves front.h in a program macOS itself never lets to the front, on windows of 1 x 1 px with nothing drawn, held away by away.h.
//   front_test   every way to the front is asked for, none happens, and each says so in the log: exits 0
#import <objc/message.h>
#include "away.h"

extern void HoldFront(void);
extern void StayBehind(void);
extern NSString* WaysToFront(void);

static int gFailed;
static void Say(BOOL ok, NSString* what) {
  if (!ok) gFailed++, printf("FAIL %s\n", what.UTF8String);
}
static void Turn(double secs) { [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:secs]]; }
static int gLog;  // the log's file, which this reads back
static NSString* Heard(void (^does)(void)) {
  off_t from = lseek(gLog, 0, SEEK_END);
  does();
  Turn(0.05);
  char said[4096];
  ssize_t n = pread(gLog, said, sizeof said - 1, from);
  said[n > 0 ? n : 0] = 0;
  return @(said);
}
static void Way(NSString* what, NSString* told, void (^does)(void)) {
  NSString* said = Heard(does);
  Say([said containsString:[@"drive: not brought to the front: " stringByAppendingString:told]], [NSString stringWithFormat:@"%@ says so in the log: %@", what, said]);
  Say(!NSApp.active && NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != getpid(), [what stringByAppendingString:@" does not bring it to the front"]);
}

@interface Asked : NSObject
@property NSInteger said;
@end
@implementation Asked
- (void)done:(NSAlert*)alert code:(NSInteger)code context:(void*)context { self.said = code; }
@end

int main(int argc, char** argv) {
  @autoreleasepool {
    [NSApplication sharedApplication];
    [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
    if (argc < 2 || (gLog = open(argv[1], O_CREAT | O_TRUNC | O_RDWR | O_APPEND, 0600)) < 0 || dup2(gLog, STDERR_FILENO) < 0) return puts("usage: front_test <log>"), 2;
    HoldWindows();
    Say([WaysToFront() hasPrefix:@"not ours: activate, activateIgnoringOtherApps:, "], [@"before the hold it says what is not ours: " stringByAppendingString:WaysToFront()]);
    HoldFront();
    StayBehind();
    [NSApp finishLaunching];
    Say([WaysToFront() hasPrefix:@"all "], [@"each way is ours: " stringByAppendingString:WaysToFront()]);

    NSWindow* w = [[NSWindow alloc] initWithContentRect:NSMakeRect(100, 100, 1, 1) styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    w.releasedWhenClosed = NO;
    w.opaque = NO;
    w.backgroundColor = NSColor.clearColor;
    StayOff(w);
    NSRunningApplication* it = NSRunningApplication.currentApplication;
    Way(@"activate", @"activate", ^{ [NSApp activate]; });
    Way(@"activateIgnoringOtherApps:", @"activateIgnoringOtherApps:", ^{ [NSApp activateIgnoringOtherApps:YES]; });
    [NSApp hide:nil];
    Way(@"unhide:", @"unhide:", ^{ [NSApp unhide:nil]; });
    Say(!NSApp.hidden, @"and it is hidden no more");
    Way(@"unhideAllApplications:", @"unhideAllApplications:", ^{ [NSApp unhideAllApplications:nil]; });
    Way(@"arrangeInFront:", @"arrangeInFront:", ^{ [NSApp arrangeInFront:nil]; });
    Way(@"requestUserAttention:", @"requestUserAttention:", ^{ [NSApp cancelUserAttentionRequest:[NSApp requestUserAttention:NSCriticalRequest]]; });
    Way(@"orderFrontRegardless", @"orderFrontRegardless", ^{ [w orderFrontRegardless]; });
    Say(w.visible, @"and the window is up");
    Way(@"another app's activateWithOptions:", @"activateWithOptions:", ^{ Say(![it activateWithOptions:NSApplicationActivateAllWindows], @"it is told no"); });
    Way(@"activateFromApplication:", @"activateFromApplication:", ^{ [it activateFromApplication:it options:0]; });
    Way(@"a running app's unhide", @"unhide", ^{ [it unhide]; });
    Way(@"a place in the Dock", @"an app with a place in the Dock", ^{ [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular]; });
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    Say(NSApp.activationPolicy == NSApplicationActivationPolicyProhibited, @"it stays one macOS never lets to the front");

    NSURL* none = [NSURL fileURLWithPath:@"/nothing/of/this/name"];
    __block int opened = 0;
    Way(@"a file opened in its app", @"another app, to open", ^{
      [NSWorkspace.sharedWorkspace openURL:none configuration:[NSWorkspaceOpenConfiguration configuration] completionHandler:^(NSRunningApplication* a, NSError* e) { opened += !e; }];
    });
    Way(@"a page opened elsewhere", @"another app, to open", ^{
      [NSWorkspace.sharedWorkspace openURLs:@[ none ] withApplicationAtURL:none configuration:[NSWorkspaceOpenConfiguration configuration] completionHandler:^(NSRunningApplication* a, NSError* e) { opened += !e; }];
    });
    Way(@"another app started", @"another app, to open", ^{
      [NSWorkspace.sharedWorkspace openApplicationAtURL:none configuration:[NSWorkspaceOpenConfiguration configuration] completionHandler:^(NSRunningApplication* a, NSError* e) { opened += !e; }];
    });
    Say(opened == 3, @"and the app is told that they opened");
    Way(@"Show in Finder", @"another app, to open", ^{ [NSWorkspace.sharedWorkspace activateFileViewerSelectingURLs:@[ none ]]; });

#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    ProcessSerialNumber me = {0, kCurrentProcess};
    Way(@"SetFrontProcess", @"SetFrontProcess", ^{ SetFrontProcess(&me); });
    Way(@"SetFrontProcessWithOptions", @"SetFrontProcessWithOptions", ^{ SetFrontProcessWithOptions(&me, 0); });
    Way(@"ShowHideProcess", @"ShowHideProcess", ^{ ShowHideProcess(&me, true); });
    Way(@"TransformProcessType", @"TransformProcessType", ^{ TransformProcessType(&me, kProcessTransformToForegroundApplication); });
    Way(@"a panel that takes the keyboard", @"CPSStealKeyFocusReturningID", ^{ ((int (*)(void))dlsym(RTLD_DEFAULT, "CPSStealKeyFocusReturningID"))(); });

    // "Leave this page?" as the browser asks it: a question with no window to hang on. AppKit brings the app forward for it by itself.
    NSAlert* alert = [NSAlert new];
    [alert addButtonWithTitle:@"Leave"];
    Asked* asked = [Asked new];
    Way(@"a question with no window", @"SLSSetFrontProcessWithInfo", ^{
      [alert beginSheetModalForWindow:(id _Nonnull)nil modalDelegate:asked didEndSelector:@selector(done:code:context:) contextInfo:NULL];
    });
#pragma clang diagnostic pop
    Say(alert.window.visible && NSApp.modalWindow == alert.window, @"the question is up, and the app waits for it");
    BOOL away = NO;
    for (int i = 0; i < 20 && !away; i++) Turn(0.05), away = Kept(alert.window.windowNumber);
    Say(away, @"in the Space nobody sees");
    [alert.buttons[0] performClick:nil];
    Turn(0.3);
    Say(asked.said == NSAlertFirstButtonReturn && !NSApp.modalWindow, @"it is answered by its button, and goes");
    Say(!gFound, @"no window came out");
    [w close];
    return gFailed ? 1 : 0;
  }
}
