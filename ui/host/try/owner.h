// Who has the window's keys (#2837): the keyboard's own events after every way of giving the keys away and getting them back.
// Whatever has them, "k k" is typed and Space is one of its letters. window.m includes it: run.sh <library> <folder> keys.
//
// The list of our own parts is in the stories, which press the same keys in each (ui/stories/pressed.blood). Here is what no story
// has: a page's view, Chromium's own windows and views, and two windows at once. What the real app shows is not here again: every
// plain key and chord (keys.py), full screen (full.py), Command W (closes.py), copying (copy.py).

#pragma once

// ---- What a test must not touch or miss

static NSPasteboard* gCopied;  // in place of the person's own
static NSPasteboard* Copied(id self, SEL sel) { return gCopied; }
static void HoldBoard(void) {
  gCopied = [NSPasteboard pasteboardWithUniqueName];
  method_setImplementation(class_getClassMethod(NSPasteboard.class, @selector(generalPasteboard)), (IMP)Copied);
}

// The menu bar's Close Tab: a chord the window let by lands here, as it would in Chromium.
@interface Menu : NSObject
@property(nonatomic) int closes;
@end
@implementation Menu
- (void)close:(id)sender { _closes++; }
@end
static Menu* gMenu;
static void MakeMenu(void) {
  gMenu = [Menu new];
  NSMenu *bar = [NSMenu new], *file = [[NSMenu alloc] initWithTitle:@"File"];
  [file addItemWithTitle:@"Close Tab" action:@selector(close:) keyEquivalent:@"w"].target = gMenu;
  [bar addItemWithTitle:@"File" action:nil keyEquivalent:@""].submenu = file;
  NSApp.mainMenu = bar;
}

// Docked DevTools, the size of the page's place; Chromium's page lies on it, smaller, and is of the same class.
static Page* Put(NSRect at) {
  Page* p = [[Page alloc] initWithFrame:at];
  [gWindow.contentView addSubview:p];
  return p;
}

// What the made-up hub was asked under a name since it started.
static int Asked(NSString* route) {
  NSMutableURLRequest* ask = [NSMutableURLRequest requestWithURL:[NSURL URLWithString:[@(getenv("INTRA_HUB_URL")) stringByAppendingString:@"/rpc"]]];
  ask.HTTPMethod = @"POST";
  [ask setValue:[@"Bearer " stringByAppendingString:@(getenv("INTRA_HUB_TOKEN"))] forHTTPHeaderField:@"Authorization"];
  ask.HTTPBody = [NSJSONSerialization dataWithJSONObject:@{@"id" : @1, @"method" : @"test.asked", @"params" : @{@"route" : route}} options:0 error:nil];
  __block int n = -1;
  __block BOOL done = NO;
  [[NSURLSession.sharedSession dataTaskWithRequest:ask completionHandler:^(NSData* d, NSURLResponse* r, NSError* e) {
    NSDictionary* said = d ? [NSJSONSerialization JSONObjectWithData:d options:0 error:nil] : nil;
    dispatch_async(dispatch_get_main_queue(), ^{ if (said[@"result"]) n = [said[@"result"][@"n"] intValue]; done = YES; });
  }] resume];
  for (double from = Now(); !done && Now() - from < 5;) Wait(0.01);
  return n;
}

// ---- Typing

// "k k", key by key as the keyboard sends them. The page that has the keys gets all three, every other one none.
static void Kk(void) { Type(@"k k"); Wait(0.1); }
static void ToPage(Page* p, NSString* when) {
  [p.typed setString:@""];
  Kk();
  Say([p.typed isEqualToString:@"k k"], [NSString stringWithFormat:@"%@: the page has the keys, '%@' with %@", when, p.typed, Holder()]);
}
// A field of ours, by its spoken name, is empty and gets them.
static void ToField(NSString* field, NSString* when) {
  Page* page = gPage;
  [page.typed setString:@""];
  Kk();
  NSString* value = @"";
  for (NSString* line in [Spoken() componentsSeparatedByString:@"\n"])
    if ([line hasPrefix:[field stringByAppendingString:@" = "]]) value = line;
  Say([value containsString:@"k k"] && !page.typed.length, [NSString stringWithFormat:@"%@: our field has the keys, %@; the page '%@', with %@", when, value.length ? value : @"it is gone", page.typed, Holder()]);
  for (int i = 0; i < 3; i++) Key(@"delete");
  Wait(0.05);
}

static NSString* const kAddress = @"Search or enter address";
static BOOL Address(void) { NSPoint p; Chord(@"t", NSEventModifierFlagCommand); return Middle(kAddress, &p); }
static void Escape(void) { Key(@"escape"); Wait(0.4); }
static void Menus(NSString* name) {
  NSPoint p;
  if (!Reach(name, &p)) return Say(NO, [@"there to press: " stringByAppendingString:name]);
  Mouse(NSEventTypeRightMouseDown, p.x, p.y, 1);
  Mouse(NSEventTypeRightMouseUp, p.x, p.y, 1);
  Wait(0.4);
}
static void PressOn(NSString* name) {
  NSPoint p;
  if (!Middle(name, &p)) return Say(NO, [@"there to press: " stringByAppendingString:name]);
  Press(p.x, p.y);
  Wait(0.3);
}
static void OnPage(void) { Press(NSMidX(gHole), NSMidY(gHole)); }

// ---- The page and our own parts

static void PageAndOurs(void) {
  OnPage();
  ToPage(gPage, @"after a press on it");
  // A key held down goes to it again and again, and so does the release.
  [gPage.typed setString:@""];
  for (int i = 0; i < 4; i++) KbDown(gWindow, 0, kVK_LeftArrow, i > 0);
  KbUp(gWindow, 0, kVK_LeftArrow);
  Say(gPage.typed.length == 4, [NSString stringWithFormat:@"an arrow held down reaches the page each time: %lu of 4", (unsigned long)gPage.typed.length]);

  Say(Address(), @"Cmd-T opens a field");
  // A page that asks for the focus by itself: autofocus, or its script.
  [gWindow makeFirstResponder:gPage];
  ToField(kAddress, @"while the page asks for the focus");
  // The window is left and come back to.
  Told(NSWindowDidResignKeyNotification, gWindow);
  Told(NSWindowDidBecomeKeyNotification, gWindow);
  ToField(kAddress, @"after another app was in front");
  PressOn(kAddress);
  ToField(kAddress, @"after a press in it");
  Escape();

  Menus(@"Design refs");
  [gPage.typed setString:@""];
  Key(@"space");
  Escape();
  Say(!gPage.typed.length, @"a key in a menu of ours is not the page's");
}

// ---- The page goes, or another comes

static void Swapped(void) {
  Page* first = gPage;
  OnPage();
  Page* next = Put(first.frame);
  [first removeFromSuperview];
  gPage = next;
  ToPage(next, @"another page in the place of the one that had them");

  // A tab put to sleep comes back as another view, and Chromium gives that one the keys by itself (browser_view.cc).
  Address();
  Page* third = Put(next.frame);
  [next removeFromSuperview];
  gPage = third;
  [gWindow makeFirstResponder:third];
  ToField(kAddress, @"the page changed while we write");
  Escape();
  ToPage(third, @"and once that field is closed");

  Chord(@"2", NSEventModifierFlagControl);
  [third.typed setString:@""];
  Kk();
  Say(!third.typed.length && NSIsEmptyRect(gHole), @"a page out of sight gets no key");
  Chord(@"1", NSEventModifierFlagControl);
  ToPage(third, @"back in sight");
}

// A page crashes: its view is hidden and refuses the keys, and the window's own asks for them, with Reload in it (webview.cc,
// sad_tab_view.cc). Reloaded, another view comes.
static void Crashed(void) {
  Beneath* own = (Beneath*)gWindow.contentView;
  for (int writing = 0; writing < 2; writing++) {
    if (writing) Address(); else OnPage();
    Page* gone = gPage;
    gone.crashed = YES;
    gone.hidden = YES;
    [gWindow makeFirstResponder:own];
    [gone.typed setString:@""];
    [own.typed setString:@""];
    if (writing) ToField(kAddress, @"the page crashed while we write");
    else {
      Kk();
      Hover(100, 300);
      Kk();
      Say([own.typed isEqualToString:@"k kk k"] && !gone.typed.length, [NSString stringWithFormat:@"the page crashed: Reload has the keys '%@', the page that is gone '%@', with %@", own.typed, gone.typed, Holder()]);
    }
    Page* next = Put(gone.frame);
    [gone removeFromSuperview];
    gPage = next;
    [gWindow makeFirstResponder:next];
    if (writing) { ToField(kAddress, @"and once it is loaded again"); Escape(); }
    ToPage(next, @"loaded again");
  }
  // Reload is pressed with a field of ours open: that is a press on the page, and whoever comes back in its place has the keys,
  // also when Chromium does not ask for them.
  Address();
  Page* gone = gPage;
  gone.crashed = YES;
  gone.hidden = YES;
  OnPage();
  Page* next = Put(gone.frame);
  [gone removeFromSuperview];
  gPage = next;
  ToPage(next, @"loaded again by a press on Reload");
  Escape();
}

// ---- Views and windows of Chromium's own, while a field of ours is open under them (over a page alone: closes.py)

static void ToolsDocked(void) {
  Address();
  NSRect all = gPage.frame;
  Page* tools = Put(all);
  Page* page = gPage;
  page.frame = NSMakeRect(all.origin.x, all.origin.y + all.size.height / 2, all.size.width, all.size.height / 2);
  [gWindow.contentView addSubview:page positioned:NSWindowAbove relativeTo:tools];
  // As when it opens: Chromium gives it the keys.
  [gWindow makeFirstResponder:tools];
  [page.typed setString:@""];
  Kk();
  Hover(100, 300);  // a step of ours in between
  Kk();
  Say([tools.typed isEqualToString:@"k kk k"] && !page.typed.length, [NSString stringWithFormat:@"docked DevTools keeps its keys: '%@', the page '%@', with %@", tools.typed, page.typed, Holder()]);
  [tools removeFromSuperview];
  page.frame = all;
  ToField(kAddress, @"DevTools closed, and they are back where they were");
  Escape();
}

// A permission or sign-in bubble, an extension's popup, a page's dialog: Escape closes each (dialog_client_view.cc, extension_view_host.cc).
@interface Shuts : Page
@end
@implementation Shuts
- (void)keyDown:(NSEvent*)e { if (e.keyCode == kVK_Escape) [self.window close]; else [super keyDown:e]; }
@end
static void Bubbles(void) {
  Address();
  NSResponder* had = gWindow.firstResponder;
  NSWindow* over = [[Chromes alloc] initWithContentRect:NSMakeRect(-20000, -20000, 300, 200) styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
  over.releasedWhenClosed = NO;
  NSWindow* ours = gOffWin;
  StayOff(over);
  gOffWin = ours;
  Page* in = [[Shuts alloc] initWithFrame:over.contentView.bounds];
  [over.contentView addSubview:in];
  [gWindow addChildWindow:over ordered:NSWindowAbove];
  EndIfShown(over);
  [over makeFirstResponder:in];
  [gPage.typed setString:@""];
  for (NSNumber* one in @[ @(kVK_ANSI_K), @(kVK_Space), @(kVK_ANSI_K) ]) { KbPress(over, 0, one.unsignedShortValue); Wait(0.05); }
  Say([in.typed isEqualToString:@"k k"] && !gPage.typed.length && gWindow.firstResponder == had, [NSString stringWithFormat:@"a bubble of Chromium's has its own keys: '%@'", in.typed]);
  // Held on, it closes no tab after the bubble.
  int tabs = Asked(@"browser-native.close"), menu = gMenu.closes;
  BOOL took = KbDown(over, NSEventModifierFlagCommand, kVK_ANSI_W, NO) == KbByWindow;
  BOOL closed = !over.visible;
  if (over.parentWindow) took = KbDown(over, NSEventModifierFlagCommand, kVK_ANSI_W, YES) == KbByWindow && took;
  Wait(0.4);
  Say(took && closed && gMenu.closes == menu && Asked(@"browser-native.close") == tabs, @"Cmd-W there closes the bubble, and nothing under it");
  [gWindow removeChildWindow:over];
  [over close];
  ToField(kAddress, @"and the keys are back where they were");
  Escape();
}

// A window of its own, with no shell of ours and hanging on no window: DevTools undocked, a page's popup window (browser_view.cc
// makes our shell for a window with tabs alone). Its Cmd-W is Chromium's, whose menu closes that window (app_controller_mac.mm),
// and nothing of ours is told.
static void OwnWindows(void) {
  Address();
  NSResponder* had = gWindow.firstResponder;
  NSWindow* own = MakeBrowser();
  NSWindow* ours = gOffWin;
  StayOff(own);
  gOffWin = ours;
  Page* in = [[Page alloc] initWithFrame:own.contentView.bounds];
  [own.contentView addSubview:in];
  [own orderBack:nil];
  EndIfShown(own);
  [own makeFirstResponder:in];
  [gPage.typed setString:@""];
  for (NSNumber* one in @[ @(kVK_ANSI_K), @(kVK_Space), @(kVK_ANSI_K) ]) { KbPress(own, 0, one.unsignedShortValue); Wait(0.05); }
  Say([in.typed isEqualToString:@"k k"] && !gPage.typed.length && gWindow.firstResponder == had, [NSString stringWithFormat:@"a window of its own has its own keys: '%@'", in.typed]);
  // `Page` writes down every key: an Escape of ours in place of Cmd-W would stand in it.
  [in.typed setString:@""];
  int tabs = Asked(@"browser-native.close"), menu = gMenu.closes;
  BOOL left = KbPress(own, NSEventModifierFlagCommand, kVK_ANSI_W) == KbByMenu;
  Wait(0.3);
  Say(left && gMenu.closes == menu + 1 && !in.typed.length && Asked(@"browser-native.close") == tabs && gWindow.firstResponder == had,
      [NSString stringWithFormat:@"Cmd-W there is Chromium's, once, and no Escape: the menu heard it %d times, its page '%@'", gMenu.closes - menu, in.typed]);
  [own close];
  ToField(kAddress, @"and our window is as it was");
  Escape();
}

// ---- Two windows

// A second window with a shell and a page of its own: what has the keys in one says nothing of the other.
static void Second(void* (*create)(void*, const char*), void (*listen)(void*, void (*)(void*, const char*), void*), int (*set_hub)(void*, const char*, const char*, const char*), void (*destroy)(void*)) {
  NSWindow* one = gWindow;
  NSView* ours = gOurs;
  Page* page = gPage;
  NSRect hole = gHole;
  Address();
  NSWindow* two = MakeBrowser();
  Called(two, @"2");
  gWindow = two;
  gPage = Put(NSZeroRect);
  StayOff(two);
  gOffWin = one;
  [two orderBack:nil];
  EndIfShown(two);
  void* shell = create((__bridge void*)two.contentView, "{}");
  Say(shell && set_hub(shell, getenv("INTRA_HUB_URL"), getenv("INTRA_HUB_TOKEN"), NULL) == 0, @"a second window opens");
  if (!shell) return;
  listen(shell, OnTell, NULL);
  gOurs = Ours(two.contentView.superview);
  NSView* shown = gOurs.superview;
  NSTimer* link = [NSTimer timerWithTimeInterval:1.0 / 120 repeats:YES block:^(NSTimer* t) { [shown tick:nil]; }];
  [NSRunLoop.currentRunLoop addTimer:link forMode:NSRunLoopCommonModes];
  for (double from = Now(); ![Spoken() containsString:@"Hacker News"] && Now() - from < 5;) Wait(0.02);
  OnPage();
  ToPage(gPage, @"in the second window, while a field of the first is written in");
  Page* second = gPage;
  gWindow = one, gOurs = ours, gPage = page, gHole = hole;
  [second.typed setString:@""];
  ToField(kAddress, @"in the first window, while a page of the second has its keys");
  Say(!second.typed.length, @"and the second window heard none of it");
  // Cmd-W in the second, as in a private window: its own shell has it, and the field open in the first stays.
  int menu = gMenu.closes;
  BOOL took = KbPress(two, NSEventModifierFlagCommand, kVK_ANSI_W) == KbByWindow;
  Wait(0.3);
  NSPoint p;
  Say(took && gMenu.closes == menu && !second.chords.length && Middle(kAddress, &p), @"Cmd-W in the second window is that window's alone");
  Escape();
  [link invalidate];
  destroy(shell);
  [two close];
}

static void Owners(void) {
  for (double from = Now(); ![Spoken() containsString:@"Hacker News"] && Now() - from < 5;) Wait(0.02);
  PageAndOurs();
  Swapped();
  Crashed();
  ToolsDocked();
  Bubbles();
  OwnWindows();
}
