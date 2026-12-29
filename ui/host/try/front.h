// Keeps a test's app from the front: the person at the Mac keeps the keyboard, whatever the app does. The one hold, for the
// driver in the real app (drive.m) and the plain window (window.m); front_test.m proves it.
//
// It was the app's own question "leave this page?" that took the front (2026-12-25): a dialog with no window to hang on, which
// AppKit brings forward by itself, with no call of the app's. So the hold is where every such way ends, in two rows:
//   the calls of AppKit that an app has (activate, unhide, a bounce in the Dock, another app opened over the person's);
//   the few calls below them, of the window server and of Launch Services, which AppKit's own code goes through too.
// Each says in the log what was asked and did not happen, as the alert sound does. The app goes on as if it had.
// Behind both (StayBehind) the app stays one macOS itself never lets to the front (NSApplicationActivationPolicyProhibited).

#pragma once
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <dlfcn.h>
#import <objc/runtime.h>

static _Atomic int gFrontAsked;  // how often something asked for the front, and did not get it
static inline void NotFront(const char* what) {
  gFrontAsked++;
  fprintf(stderr, "drive: not brought to the front: %s\n", what);
}

// ---- What an app calls

static void DActivate(id self, SEL sel) { NotFront(sel_getName(sel)); }
static void DActivateOver(id self, SEL sel, BOOL over) { NotFront(sel_getName(sel)); }
static IMP gActivateOver;
static BOOL DActivateRunning(NSRunningApplication* self, SEL sel, NSUInteger how) { return NotFront(sel_getName(sel)), NO; }
static BOOL DActivateFrom(NSRunningApplication* self, SEL sel, id from, NSUInteger how) { return NotFront(sel_getName(sel)), NO; }
static BOOL DUnhideRunning(NSRunningApplication* self, SEL sel) { return NotFront(sel_getName(sel)), NO; }
static void DUnhide(NSApplication* self, SEL sel, id sender) {
  NotFront(sel_getName(sel));
  [self unhideWithoutActivation];
}
static NSInteger DBounce(id self, SEL sel, NSInteger how) { return NotFront("requestUserAttention: (a bounce in the Dock)"), 0; }
// These two order the app's own windows, in the Space nobody sees (away.h), and that they still do.
static IMP gArrange, gRegardless;
static void DArrange(id self, SEL sel, id sender) {
  NotFront("arrangeInFront: (its windows are ordered among themselves)");
  ((void (*)(id, SEL, id))gArrange)(self, sel, sender);
}
static void DRegardless(NSWindow* self, SEL sel) {
  NotFront("orderFrontRegardless (the window is ordered among the app's own)");
  ((void (*)(id, SEL))gRegardless)(self, sel);
}
// Another app, or the Finder, over what the person does. The app is told that it opened.
typedef void (^Opened)(NSRunningApplication*, NSError*);
static void NotOpened(id what, Opened done) {
  NotFront([NSString stringWithFormat:@"another app, to open %@", [what isKindOfClass:NSArray.class] ? [what componentsJoinedByString:@", "] : what].UTF8String);
  if (done) dispatch_async(dispatch_get_main_queue(), ^{ done(NSRunningApplication.currentApplication, nil); });
}
static BOOL DOpen(id self, SEL sel, id what) { return NotOpened(what, nil), YES; }
static void DShow(id self, SEL sel, id what) { NotOpened(what, nil); }
static BOOL DSelect(id self, SEL sel, id what, id root) { return NotOpened(what, nil), YES; }
static void DOpenHow(id self, SEL sel, id what, id how, Opened done) { NotOpened(what, done); }
static void DOpenWith(id self, SEL sel, id what, id app, id how, Opened done) { NotOpened(what, done); }

static BOOL gStays;  // from here on macOS keeps the app from the front by itself
static IMP gPolicy;
static BOOL DPolicy(NSApplication* self, SEL sel, NSInteger policy) {
  if (policy == NSApplicationActivationPolicyRegular) NotFront("an app with a place in the Dock");
  return ((BOOL (*)(id, SEL, NSInteger))gPolicy)(self, sel, gStays ? NSApplicationActivationPolicyProhibited : policy);
}

static struct { const char *of, *name; IMP mine; IMP* was; } gFronts[] = {
    {"NSApplication", "activate", (IMP)DActivate, NULL},
    {"NSApplication", "activateIgnoringOtherApps:", (IMP)DActivateOver, &gActivateOver},
    {"NSApplication", "unhide:", (IMP)DUnhide, NULL},
    {"NSApplication", "unhideAllApplications:", (IMP)DUnhide, NULL},
    {"NSApplication", "arrangeInFront:", (IMP)DArrange, &gArrange},
    {"NSApplication", "requestUserAttention:", (IMP)DBounce, NULL},
    {"NSApplication", "setActivationPolicy:", (IMP)DPolicy, &gPolicy},
    {"NSRunningApplication", "activateWithOptions:", (IMP)DActivateRunning, NULL},
    {"NSRunningApplication", "activateFromApplication:options:", (IMP)DActivateFrom, NULL},
    {"NSRunningApplication", "unhide", (IMP)DUnhideRunning, NULL},
    {"NSWindow", "orderFrontRegardless", (IMP)DRegardless, &gRegardless},
    {"NSWorkspace", "openURL:", (IMP)DOpen, NULL},
    {"NSWorkspace", "openURL:configuration:completionHandler:", (IMP)DOpenHow, NULL},
    {"NSWorkspace", "openURLs:withApplicationAtURL:configuration:completionHandler:", (IMP)DOpenWith, NULL},
    {"NSWorkspace", "openApplicationAtURL:configuration:completionHandler:", (IMP)DOpenHow, NULL},
    {"NSWorkspace", "openFile:", (IMP)DOpen, NULL},
    {"NSWorkspace", "launchApplication:", (IMP)DOpen, NULL},
    {"NSWorkspace", "activateFileViewerSelectingURLs:", (IMP)DShow, NULL},
    {"NSWorkspace", "selectFile:inFileViewerRootedAtPath:", (IMP)DSelect, NULL},
};

// ---- What lies below: AppKit's own ways end here too

#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
static OSStatus DTransform(const ProcessSerialNumber* it, ProcessApplicationTransformState to) {
  if (to != kProcessTransformToForegroundApplication) return TransformProcessType(it, to);
  return NotFront("TransformProcessType, to an app with a place in the Dock"), noErr;
}
static OSErr DShowHide(const ProcessSerialNumber* it, Boolean show) {
  if (!show) return ShowHideProcess(it, show);
  return NotFront("ShowHideProcess"), noErr;
}
// None of these is passed on, so what they are given is not looked at.
#define BELOW(f) extern int f(); static int D##f(void) { return NotFront(#f), 0; }
#define KNOWN(f) static int D##f(void) { return NotFront(#f), 0; }
BELOW(SLSSetFrontProcessWithInfo)  // every one of AppKit's: activate, unhide, an alert with no window to hang on
BELOW(CPSSetFrontProcess)
BELOW(CPSSetFrontProcessWithOptions)
BELOW(_CPSSetFrontProcessWithOptions)
BELOW(CPSStealKeyFocus)  // the keyboard alone, for a panel over another app
BELOW(CPSStealKeyFocusReturningID)
BELOW(CPSBringNextToFront)
BELOW(CPSPostShowReq)
BELOW(_LSRequestProcessBecomeFrontmost)
BELOW(_LSSetFrontApplication)
KNOWN(SetFrontProcess)
KNOWN(SetFrontProcessWithOptions)
#undef BELOW
#undef KNOWN
#define ROW(f) {(const void*)D##f, (const void*)f}
// macOS reads this as it loads a library, and never in a program: window.sh makes one of this file for the plain window.
__attribute__((used, section("__DATA,__interpose"))) static struct { const void* mine; const void* theirs; } gBelow[] = {
    ROW(SLSSetFrontProcessWithInfo), ROW(CPSSetFrontProcess), ROW(CPSSetFrontProcessWithOptions), ROW(_CPSSetFrontProcessWithOptions),
    ROW(CPSStealKeyFocus), ROW(CPSStealKeyFocusReturningID), ROW(CPSBringNextToFront), ROW(CPSPostShowReq),
    ROW(_LSRequestProcessBecomeFrontmost), ROW(_LSSetFrontApplication), ROW(SetFrontProcess), ROW(SetFrontProcessWithOptions),
    {(const void*)DTransform, (const void*)TransformProcessType}, {(const void*)DShowHide, (const void*)ShowHideProcess},
};
#undef ROW
#pragma clang diagnostic pop

// ----

void HoldFront(void) {
  for (size_t i = 0; i < sizeof gFronts / sizeof *gFronts; i++) {
    Method m = class_getInstanceMethod(objc_getClass(gFronts[i].of), sel_registerName(gFronts[i].name));
    IMP was = m ? method_setImplementation(m, gFronts[i].mine) : NULL;
    if (gFronts[i].was) *gFronts[i].was = was;
    if (m) continue;
    // Without it the person could lose the keyboard, so the run ends here instead.
    fprintf(stderr, "FAIL this macOS has no -[%s %s]; the app cannot be kept from the front\n", gFronts[i].of, gFronts[i].name);
    _exit(70);
  }
}
// From here on macOS keeps the app from the front by itself, for a way nobody knew of.
void StayBehind(void) {
  gStays = YES;
  [NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
}
// Whether each way is ours, asked and not taken for granted: "all N are ours", or the ones that are not. It shows nothing: AppKit's own way is
// walked only when macOS would refuse it as well.
NSString* WaysToFront(void) {
  NSMutableArray* theirs = [NSMutableArray array];
  int n = 0;
  for (size_t i = 0; i < sizeof gFronts / sizeof *gFronts; i++, n++) {
    Class c = objc_getClass(gFronts[i].of);
    if (c == NSApplication.class && NSApp) c = object_getClass(NSApp);
    if (class_getMethodImplementation(c, sel_registerName(gFronts[i].name)) != gFronts[i].mine) [theirs addObject:@(gFronts[i].name)];
  }
  // Another library's call by the name, as AppKit's is.
  const char* below[] = {"SLSSetFrontProcessWithInfo", "CPSSetFrontProcess", "CPSSetFrontProcessWithOptions", "_CPSSetFrontProcessWithOptions", "CPSStealKeyFocus",
                         "CPSStealKeyFocusReturningID", "CPSBringNextToFront", "CPSPostShowReq", "_LSRequestProcessBecomeFrontmost", "_LSSetFrontApplication",
                         "SetFrontProcess", "SetFrontProcessWithOptions", "TransformProcessType", "ShowHideProcess"};
  for (size_t i = 0; i < sizeof below / sizeof *below; i++, n++)
    if (dlsym(RTLD_DEFAULT, below[i]) != gBelow[i].mine) [theirs addObject:@(below[i])];
  if (NSApp.activationPolicy != NSApplicationActivationPolicyProhibited) [theirs addObject:@"macOS would let it to the front"];
  else {
    n++;
    int asked = gFrontAsked;
    if (gActivateOver) ((void (*)(id, SEL, BOOL))gActivateOver)(NSApp, @selector(activateIgnoringOtherApps:), YES);
    if (gFrontAsked == asked) [theirs addObject:@"AppKit's own way"];
    gFrontAsked = asked;  // this one was only a look
  }
  if (NSApp.active) [theirs addObject:@"it is the active app"];
  return theirs.count ? [@"not ours: " stringByAppendingString:[theirs componentsJoinedByString:@", "]] : [NSString stringWithFormat:@"all %d are ours", n];
}
