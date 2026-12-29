// Intra Try: the only app that computer use is tried on. One window with made-up things to read, press and write in. It
// writes every event and change that reached it to the file it is started with, a JSON object a line, so that whoever
// tries does not have to believe what the tools say of themselves.
//
//   open -g -n "Intra Try.app" --args <log>        opened behind what the person does

#import <Cocoa/Cocoa.h>

static NSFileHandle *book;

static void note(NSString *what, NSString *where, NSString *value) {
    NSDictionary *line = @{@"at": @(NSProcessInfo.processInfo.systemUptime), @"what": what, @"where": where ?: @"", @"value": value ?: @"", @"front": @((BOOL)NSApp.isActive)};
    NSMutableData *data = [[NSJSONSerialization dataWithJSONObject:line options:NSJSONWritingSortedKeys error:nil] mutableCopy];
    [data appendBytes:"\n" length:1];
    [book writeData:data];
}

/// A field to drag over: says where a press began and where it was let go.
@interface Ground : NSView
@end
@implementation Ground
- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)isAccessibilityElement { return YES; }
- (NSAccessibilityRole)accessibilityRole { return NSAccessibilityLayoutAreaRole; }
- (NSString *)accessibilityLabel { return @"Ground"; }
- (void)drawRect:(NSRect)dirty {
    [NSColor.quaternaryLabelColor setFill];
    NSRectFill(self.bounds);
}
- (void)say:(NSString *)what event:(NSEvent *)event {
    NSPoint at = [self convertPoint:event.locationInWindow fromView:nil];
    note(what, @"Ground", [NSString stringWithFormat:@"%.0f,%.0f", at.x, at.y]);
}
- (void)mouseDown:(NSEvent *)event { [self say:@"down" event:event]; }
- (void)mouseDragged:(NSEvent *)event { [self say:@"drag" event:event]; }
- (void)mouseUp:(NSEvent *)event { [self say:@"up" event:event]; }
@end

@interface Try : NSObject <NSApplicationDelegate, NSTextFieldDelegate, NSTableViewDataSource, NSTableViewDelegate, NSWindowDelegate>
@property NSWindow *window;
@property NSTextField *words;
@property NSSecureTextField *secret;
@property NSTableView *list;
@property NSUInteger presses;
@end

@implementation Try

- (void)add:(NSView *)view at:(NSRect)frame called:(NSString *)name {
    view.frame = frame;
    view.accessibilityLabel = name;
    [self.window.contentView addSubview:view];
}

- (NSButton *)button:(NSString *)name does:(SEL)deed at:(NSRect)frame {
    NSButton *button = [NSButton buttonWithTitle:name target:self action:deed];
    [self add:button at:frame called:name];
    return button;
}

- (void)applicationDidFinishLaunching:(NSNotification *)done {
    [self makeMenu];
    self.window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 520, 420) styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable backing:NSBackingStoreBuffered defer:NO];
    self.window.title = @"Intra Try";
    self.window.releasedWhenClosed = NO;
    self.window.delegate = self;
    self.words = [NSTextField new];
    self.words.placeholderString = @"Words";
    self.words.delegate = self;
    [self add:self.words at:NSMakeRect(20, 370, 300, 24) called:@"Words"];
    self.secret = [NSSecureTextField new];
    // Made up. It must never come out of a tool.
    self.secret.stringValue = @"made-up-secret-4711";
    self.secret.delegate = self;
    [self add:self.secret at:NSMakeRect(20, 334, 300, 24) called:@"Password"];
    [self button:@"Count" does:@selector(count:) at:NSMakeRect(340, 366, 160, 32)];
    [self button:@"Ask first" does:@selector(ask:) at:NSMakeRect(340, 330, 160, 32)];
    [self button:@"Open a file" does:@selector(openFile:) at:NSMakeRect(340, 294, 160, 32)];
    [self button:@"Save a file" does:@selector(saveFile:) at:NSMakeRect(340, 258, 160, 32)];
    [self add:[Ground new] at:NSMakeRect(340, 20, 160, 220) called:@"Ground"];
    self.list = [NSTableView new];
    NSTableColumn *column = [[NSTableColumn alloc] initWithIdentifier:@"row"];
    column.title = @"Rows";
    column.width = 270;
    [self.list addTableColumn:column];
    self.list.dataSource = self;
    self.list.delegate = self;
    NSScrollView *scroll = [NSScrollView new];
    scroll.documentView = self.list;
    scroll.hasVerticalScroller = YES;
    [self add:scroll at:NSMakeRect(20, 20, 300, 300) called:@"Rows"];
    scroll.contentView.postsBoundsChangedNotifications = YES;
    [NSNotificationCenter.defaultCenter addObserverForName:NSViewBoundsDidChangeNotification object:scroll.contentView queue:nil usingBlock:^(NSNotification *moved) {
        note(@"scroll", @"Rows", [NSString stringWithFormat:@"%.0f", scroll.contentView.bounds.origin.y]);
    }];
    [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *event) {
        note(@"key", self.window.firstResponder.className, [NSString stringWithFormat:@"%hu %@ %lu", event.keyCode, event.characters, (unsigned long)(event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask)]);
        return event;
    }];
    [self.window center];
    // Behind what the person has in front: it never takes the front by itself.
    [self.window orderBack:nil];
    note(@"ready", @"", [NSString stringWithFormat:@"%ld", (long)self.window.windowNumber]);
}

- (void)makeMenu {
    NSMenu *bar = [NSMenu new];
    NSMenuItem *app = [bar addItemWithTitle:@"" action:nil keyEquivalent:@""], *things = [bar addItemWithTitle:@"" action:nil keyEquivalent:@""];
    app.submenu = [NSMenu new];
    [app.submenu addItemWithTitle:@"Quit Intra Try" action:@selector(terminate:) keyEquivalent:@"q"];
    things.submenu = [[NSMenu alloc] initWithTitle:@"Things"];
    [things.submenu addItemWithTitle:@"Mark" action:@selector(mark:) keyEquivalent:@"m"].target = self;
    NSApp.mainMenu = bar;
}

- (void)applicationDidBecomeActive:(NSNotification *)done { note(@"front", @"", @"yes"); }
- (void)applicationDidResignActive:(NSNotification *)done { note(@"front", @"", @"no"); }
- (void)applicationWillTerminate:(NSNotification *)done { note(@"quit", @"", @""); }
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)app { return YES; }

- (void)count:(id)from { note(@"press", @"Count", [NSString stringWithFormat:@"%lu", (unsigned long)++self.presses]); }
- (void)mark:(id)from { note(@"menu", @"Mark", @""); }

- (void)controlTextDidChange:(NSNotification *)change {
    NSTextField *field = change.object;
    // Of the password only that it changed.
    note(@"text", field == self.secret ? @"Password" : @"Words", field == self.secret ? @"" : field.stringValue);
}

- (void)ask:(id)from {
    NSAlert *alert = [NSAlert new];
    alert.messageText = @"Go on?";
    [alert addButtonWithTitle:@"Yes"];
    [alert addButtonWithTitle:@"No"];
    [alert beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse said) { note(@"sheet", @"Go on?", said == NSAlertFirstButtonReturn ? @"yes" : @"no"); }];
    note(@"sheet", @"Go on?", @"open");
}

- (void)show:(NSSavePanel *)panel called:(NSString *)name {
    // Never a folder of the person's: the one the log is in.
    panel.directoryURL = [NSURL fileURLWithPath:NSProcessInfo.processInfo.arguments[1].stringByDeletingLastPathComponent];
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse said) { note(@"panel", name, said == NSModalResponseOK ? panel.URL.lastPathComponent : @"cancelled"); }];
    note(@"panel", name, @"open");
}
- (void)openFile:(id)from { [self show:NSOpenPanel.openPanel called:@"Open"]; }
- (void)saveFile:(id)from {
    NSSavePanel *panel = NSSavePanel.savePanel;
    panel.nameFieldStringValue = @"tried.txt";
    [self show:panel called:@"Save"];
}

- (NSInteger)numberOfRowsInTableView:(NSTableView *)table { return 200; }
- (NSView *)tableView:(NSTableView *)table viewForTableColumn:(NSTableColumn *)column row:(NSInteger)row { return [NSTextField labelWithString:[NSString stringWithFormat:@"Row %ld", (long)row + 1]]; }
- (void)tableViewSelectionDidChange:(NSNotification *)change { note(@"row", @"Rows", [NSString stringWithFormat:@"%ld", (long)self.list.selectedRow + 1]); }

@end

int main(int count, const char **given) {
    @autoreleasepool {
        if (count < 2 || given[1][0] != '/') {
            fprintf(stderr, "usage: open -g -n \"Intra Try.app\" --args <log, by its whole path>\n");
            return 2;
        }
        NSString *path = @(given[1]);
        [NSFileManager.defaultManager createFileAtPath:path contents:nil attributes:@{NSFilePosixPermissions: @0600}];
        book = [NSFileHandle fileHandleForWritingAtPath:path];
        if (!book) {
            fprintf(stderr, "Intra Try: %s cannot be written\n", given[1]);
            return 1;
        }
        // It goes by itself, also when whoever tries has died.
        [NSTimer scheduledTimerWithTimeInterval:600 repeats:NO block:^(NSTimer *timer) { [NSApp terminate:nil]; }];
        [NSApplication sharedApplication];
        NSApp.activationPolicy = NSApplicationActivationPolicyRegular;
        static Try *mine;
        mine = [Try new];
        NSApp.delegate = mine;
        [NSApp run];
    }
    return 0;
}
