// Files from the Mac, as the screens take them: {"name", "type", "data"}, `data` in base64. The picker, the
// clipboard and what is dropped on the window; and folders to work in, and the person's own browser. shell_wants says what a screen asked for, shell_gives answers.
#import "host.h"
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>

// A message takes 10 MB (composer/attach.blood). What is past it goes over as its size alone, never read.
static const NSUInteger kMost = 10 * 1024 * 1024;

static NSDictionary* File(NSString* name, UTType* type, NSData* data) {
  return @{@"name" : name, @"type" : type.preferredMIMEType ?: @"", @"data" : [data base64EncodedStringWithOptions:0] ?: @""};
}

// Reads them beside the main thread, then calls `done` on it.
static void Read(NSArray<NSURL*>* urls, void (^done)(NSArray*)) {
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    NSMutableArray* files = [NSMutableArray array];
    NSUInteger read = 0;
    for (NSURL* url in urls) {
      NSDictionary* is = [url resourceValuesForKeys:@[ NSURLFileSizeKey, NSURLContentTypeKey, NSURLIsRegularFileKey ] error:nil];
      NSUInteger size = [is[NSURLFileSizeKey] unsignedIntegerValue];
      BOOL plain = [is[NSURLIsRegularFileKey] boolValue], over = plain && read + size > kMost;
      NSMutableDictionary* f = [File(url.lastPathComponent, is[NSURLContentTypeKey], plain && !over ? [NSData dataWithContentsOfURL:url] : nil) mutableCopy];
      if (over) f[@"size"] = @(MAX(size, kMost + 1));
      else read += size;
      [files addObject:f];
    }
    dispatch_async(dispatch_get_main_queue(), ^{ done(files); });
  });
}

static NSArray<NSURL*>* Urls(NSPasteboard* board) {
  return [board readObjectsForClasses:@[ NSURL.class ] options:@{NSPasteboardURLReadingFileURLsOnlyKey : @YES}] ?: @[];
}

// A copied picture that is no file, as a PNG.
static NSData* Copied(NSPasteboard* board) {
  NSData* png = [board dataForType:NSPasteboardTypePNG];
  if (png) return png;
  NSData* tiff = [board dataForType:NSPasteboardTypeTIFF];
  return tiff ? [[NSBitmapImageRep imageRepWithData:tiff] representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
}

// Whether the clipboard's HTML is a picture and no words, as a browser's Copy Image puts beside the picture's address.
// The picture is what was copied then, as in T3 Code; rich text with its picture stays text.
static BOOL OnlyImage(NSPasteboard* board) {
  NSString* html = [board stringForType:NSPasteboardTypeHTML];
  if (!html || [html rangeOfString:@"<img" options:NSCaseInsensitiveSearch].location == NSNotFound) return NO;
  NSString* bare = [html stringByReplacingOccurrencesOfString:@"(?is)<!--.*?-->|<(style|script|title)\\b.*?</\\1>|<[^>]*>|&nbsp;" withString:@"" options:NSRegularExpressionSearch range:NSMakeRange(0, html.length)];
  return ![bare stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].length;
}

// Which page or file was asked for.
static NSString* Said(uint64_t shell) {
  NSMutableData* said = [NSMutableData dataWithLength:4096];
  size_t n = shell_link(shell, said.mutableBytes, said.length);
  if (n > said.length) {
    said.length = n;
    n = shell_link(shell, said.mutableBytes, n);
  }
  return [[NSString alloc] initWithBytes:said.bytes length:n encoding:NSUTF8StringEncoding] ?: @"";
}

// A file by its path or its address; none for anything else.
static NSURL* Local(NSString* src) {
  NSURL* url = [src hasPrefix:@"/"] ? [NSURL fileURLWithPath:src] : [src hasPrefix:@"file:///"] ? [NSURL URLWithString:src] : nil;
  url = url.URLByResolvingSymlinksInPath;
  NSNumber* plain = nil;
  return [url getResourceValue:&plain forKey:NSURLIsRegularFileKey error:nil] && plain.boolValue ? url : nil;
}

// A copy of `from`, or of `data`, in `folder`, beside what has its name there. Its name, or nil.
static NSString* Keep(NSURL* from, NSData* data, NSString* name, NSURL* folder) {
  name = [[name stringByReplacingOccurrencesOfString:@"/" withString:@"-"] stringByReplacingOccurrencesOfString:@":" withString:@"-"];
  while ([name hasPrefix:@"."]) name = [name substringFromIndex:1];
  if (!name.length) name = @"Untitled";
  for (int i = 0; i < 1000; i++) {
    NSString* as = i ? [[name.stringByDeletingPathExtension stringByAppendingFormat:@" (%d)", i] stringByAppendingPathExtension:name.pathExtension] ?: name : name;
    NSURL* to = [folder URLByAppendingPathComponent:as];
    NSError* e = nil;
    if (from ? [NSFileManager.defaultManager copyItemAtURL:from toURL:to error:&e] : [data writeToURL:to options:NSDataWritingWithoutOverwriting error:&e]) return as;
    if (e.code != NSFileWriteFileExistsError) return nil;
  }
  return nil;
}

@implementation IntraView (Files)

- (void)give:(unsigned)what json:(NSDictionary*)said {
  NSData* json = said ? [NSJSONSerialization dataWithJSONObject:said options:0 error:nil] : NSData.data;
  if (self.shell) shell_gives(self.shell, what, json.bytes, json.length);
}

- (BOOL)serveFiles {
  BOOL gave = NO;
  for (unsigned what; self.shell && (what = shell_wants(self.shell)) != SHELL_FILES_NONE;) {
    if (what == SHELL_FILES_PICK) [self pick];
    else if (what == SHELL_FILES_FOLDERS) [self pickFolders];
    else if (what == SHELL_FILES_LINK) [self openLink];
    else if (what == SHELL_FILES_SHOW) [self pickPage];
    else if (what == SHELL_FILES_CARRY) [self lift];
    else if (what == SHELL_FILES_TRASH || what == SHELL_FILES_BACK || what == SHELL_FILES_FOLDER) [self move:what];
    else if (what == SHELL_FILES_SAVE || what == SHELL_FILES_COPY_PICTURE || what == SHELL_FILES_COPY_FILE) [self hand:what];
    else gave = [self paste:NSPasteboard.generalPasteboard] || gave;
  }
  return gave;
}

- (void)pick {
  NSOpenPanel* panel = [NSOpenPanel openPanel];
  panel.allowsMultipleSelection = YES;
  panel.prompt = @"Attach";
  __weak IntraView* weak = self;
  [self show:panel then:^(NSArray<NSURL*>* urls) {
    Read(urls, ^(NSArray* files) {
      [weak give:SHELL_FILES_PICK json:@{@"files" : files}];
      [weak step];
    });
  }];
}

// Their paths, and as they are said from home; nothing in them is read.
- (void)pickFolders {
  NSOpenPanel* panel = [NSOpenPanel openPanel];
  panel.canChooseDirectories = panel.canCreateDirectories = YES;
  panel.canChooseFiles = NO;
  panel.allowsMultipleSelection = YES;
  panel.prompt = @"Choose";
  __weak IntraView* weak = self;
  [self show:panel then:^(NSArray<NSURL*>* urls) {
    NSMutableArray* folders = [NSMutableArray array];
    NSString* home = [NSHomeDirectory() stringByAppendingString:@"/"];
    for (NSURL* url in urls) {
      NSString* path = url.path;
      [folders addObject:@{@"path" : path, @"relative" : [path hasPrefix:home] ? [path substringFromIndex:home.length] : path}];
    }
    [weak give:SHELL_FILES_FOLDERS json:@{@"folders" : folders}];
    [weak step];
  }];
}

// The browser's Open File: one, by its address.
- (void)pickPage {
  __weak IntraView* weak = self;
  [self show:[NSOpenPanel openPanel] then:^(NSArray<NSURL*>* urls) {
    [weak give:SHELL_FILES_SHOW json:@{@"url" : urls.firstObject.absoluteString ?: @""}];
    [weak step];
  }];
}

// What was chosen, or nothing.
- (void)show:(NSOpenPanel*)panel then:(void (^)(NSArray<NSURL*>*))done {
  __weak IntraView* weak = self;
  // On its own turn: a sheet runs the window's events, and this is inside a step.
  dispatch_async(dispatch_get_main_queue(), ^{
    if (!weak.window) return;
    [panel beginSheetModalForWindow:weak.window completionHandler:^(NSModalResponse r) { done(r == NSModalResponseOK ? panel.URLs : @[]); }];
  });
}

// A page of the web in the browser the person uses, where they are signed in. Where that is Intra, in Safari: a tab of
// ours would open behind the page that asked. A window on no display has nobody at it, and nothing comes up.
- (void)openLink {
  NSURL* url = [NSURL URLWithString:Said(self.shell)];
  __weak IntraView* weak = self;
  void (^told)(BOOL) = ^(BOOL open) {
    dispatch_async(dispatch_get_main_queue(), ^{
      [weak give:SHELL_FILES_LINK json:open ? @{} : nil];
      [weak step];
    });
  };
  if (![url.scheme.lowercaseString isEqualToString:@"https"] || !url.host.length) return told(NO);
  if (!self.onDisplay) return told(YES);
  NSWorkspace* mac = NSWorkspace.sharedWorkspace;
  NSURL* app = [mac URLForApplicationToOpenURL:url];
  if (!app || [app.URLByResolvingSymlinksInPath isEqual:NSBundle.mainBundle.bundleURL.URLByResolvingSymlinksInPath]) app = [mac URLForApplicationWithBundleIdentifier:@"com.apple.Safari"];
  if (!app) return told(NO);
  [mac openURLs:@[ url ] withApplicationAtURL:app configuration:[NSWorkspaceOpenConfiguration configuration] completionHandler:^(NSRunningApplication* it, NSError* e) {
    // A browser that had to start first comes up behind us, unless we hand the front over.
    dispatch_async(dispatch_get_main_queue(), ^{
      if (!it || !NSApp.active) return;
      [NSApp yieldActivationToApplication:it];
      [it activateFromApplication:NSRunningApplication.currentApplication options:0];
    });
    told(!e);
  }];
}

// Keeps a file in the Downloads of whose home the app runs in, which a walk has its own of, or puts it on the clipboard.
- (void)hand:(unsigned)what {
  NSDictionary* of = [NSJSONSerialization JSONObjectWithData:[Said(self.shell) dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
  NSString *src = of[@"src"] ?: @"", *name = of[@"name"] ?: @"";
  NSURL* folder = [NSURL fileURLWithPath:[(NSProcessInfo.processInfo.environment[@"HOME"] ?: NSHomeDirectory()) stringByAppendingPathComponent:@"Downloads"]];
  __weak IntraView* weak = self;
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    NSURL* file = Local(src);
    NSData* data = [src hasPrefix:@"data:"] ? [NSData dataWithContentsOfURL:[NSURL URLWithString:src]] : nil;
    NSString* saved = nil;
    NSData* png = nil;
    if (what == SHELL_FILES_SAVE && (file || data)) {
      [NSFileManager.defaultManager createDirectoryAtURL:folder withIntermediateDirectories:YES attributes:nil error:nil];
      NSString* as = file ? file.lastPathComponent : name;
      NSString* type = [[src substringToIndex:MIN(src.length, 80)] componentsSeparatedByCharactersInSet:[NSCharacterSet characterSetWithCharactersInString:@":;,"]][file ? 0 : 1];
      if (!file && !as.pathExtension.length) as = [as stringByAppendingPathExtension:[UTType typeWithMIMEType:type].preferredFilenameExtension ?: @"png"];
      saved = Keep(file, data, as, folder);
    } else if (what == SHELL_FILES_COPY_PICTURE && (file || data)) {
      NSData* all = data ?: [NSData dataWithContentsOfURL:file];
      NSData* tiff = [NSBitmapImageRep imageRepWithData:all] ? all : [[NSImage alloc] initWithData:all].TIFFRepresentation;
      png = tiff ? [[NSBitmapImageRep imageRepWithData:tiff] representationUsingType:NSBitmapImageFileTypePNG properties:@{}] : nil;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
      NSPasteboard* board = NSPasteboard.generalPasteboard;
      BOOL did = saved != nil;
      if (png || (what == SHELL_FILES_COPY_FILE && file)) {
        [board clearContents];
        did = png ? [board setData:png forType:NSPasteboardTypePNG] : [board writeObjects:@[ file ]];
      }
      [weak give:what json:did ? (saved ? @{@"saved" : saved} : @{}) : nil];
      [weak step];
    });
  });
}

// Puts a file in the Trash and says where it is there, takes it out again to where it was, or shows a folder in the Finder.
- (void)move:(unsigned)what {
  NSDictionary* of = [NSJSONSerialization JSONObjectWithData:[Said(self.shell) dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
  NSURL *file = Local(of[@"src"] ?: @""), *to = nil;
  NSFileManager* files = NSFileManager.defaultManager;
  BOOL did = NO;
  if (what == SHELL_FILES_TRASH) did = file && [files trashItemAtURL:file resultingItemURL:&to error:nil];
  // Never over a file that took its place meanwhile.
  else if (what == SHELL_FILES_BACK) did = file && [files moveItemAtURL:file toURL:(to = [NSURL fileURLWithPath:of[@"to"] ?: @""]) error:nil];
  // A window on no display has nobody at it, and nothing comes up.
  else did = [of[@"src"] hasPrefix:@"/"] && (!self.onDisplay || [NSWorkspace.sharedWorkspace selectFile:nil inFileViewerRootedAtPath:of[@"src"]]);
  [self give:what json:did ? @{@"at" : to.path ?: @""} : nil];
}

// ---- A file dragged out of the window

// The file itself, so that the Finder copies it with the marks macOS keeps on it, as Chromium's `DragDownloadItem` does.
- (void)lift {
  NSDictionary* of = [NSJSONSerialization JSONObjectWithData:[Said(self.shell) dataUsingEncoding:NSUTF8StringEncoding] options:0 error:nil];
  if (self.lifting) return [self give:SHELL_FILES_CARRY json:@{}];  // asked again before the Mac had it
  NSURL* file = Local(of[@"src"] ?: @"");
  NSEvent* e = self.held;
  // Let go in the meantime there is nothing to drag, which is no fault.
  [self give:SHELL_FILES_CARRY json:file || !e ? @{} : nil];
  if (!file || !e) return;
  NSImage* icon = [[NSWorkspace.sharedWorkspace iconForFile:file.path] copy];
  icon.size = NSMakeSize(32, 32);
  NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
  NSDraggingItem* item = [[NSDraggingItem alloc] initWithPasteboardWriter:file];
  [item setDraggingFrame:NSMakeRect(p.x - 16, p.y - 16, 32, 32) contents:icon];
  // The Mac has the pointer from here on, and ours never hears that it was let go: far off, so that it presses nothing.
  [self.ours mouseUp:[NSEvent mouseEventWithType:NSEventTypeLeftMouseUp location:NSMakePoint(-10000, -10000) modifierFlags:0 timestamp:e.timestamp
                                    windowNumber:e.windowNumber context:nil eventNumber:e.eventNumber clickCount:1 pressure:0]];
  self.held = nil;
  self.lifting = YES;
  [self beginDraggingSessionWithItems:@[ item ] event:e source:self].animatesToStartingPositionsOnCancelOrFail = YES;
}

- (NSDragOperation)draggingSession:(NSDraggingSession*)s sourceOperationMaskForDraggingContext:(NSDraggingContext)c { return NSDragOperationCopy; }
- (BOOL)ignoreModifierKeysForDraggingSession:(NSDraggingSession*)s { return YES; }
- (void)draggingSession:(NSDraggingSession*)s endedAtPoint:(NSPoint)p operation:(NSDragOperation)o { self.lifting = NO; }

// Whether it answered at once: files are read first.
- (BOOL)paste:(NSPasteboard*)board {
  NSArray* urls = Urls(board);
  if (urls.count) {
    __weak IntraView* weak = self;
    Read(urls, ^(NSArray* files) {
      [weak give:SHELL_FILES_PASTE json:@{@"text" : @"", @"files" : files}];
      [weak step];
    });
    return NO;
  }
  NSString* text = [board stringForType:NSPasteboardTypeString];
  NSData* png = !text.length || OnlyImage(board) ? Copied(board) : nil;
  [self give:SHELL_FILES_PASTE json:@{@"text" : png ? @"" : text ?: @"", @"files" : png ? @[ File(@"Pasted image.png", UTTypePNG, png) ] : @[]}];
  return YES;
}

// ---- Files carried over the window

- (void)carry:(BOOL)over at:(NSPoint)p {
  if (over == self.carrying) return;
  self.carrying = over;
  [self give:over ? SHELL_FILES_OVER : SHELL_FILES_OUT json:over ? @{@"x" : @(p.x), @"y" : @(p.y)} : @{}];
  [self step];
}

// Where they are, for the rows that open under them (ui/kit/spring.blood) and the sidebar that comes at the edge.
- (void)held:(BOOL)over at:(NSPoint)p {
  if (!self.shell) return;
  shell_carried(self.shell, p.x, p.y, over, NULL, 0);
  [self step];
}

- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)d { return [self draggingUpdated:d]; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)d {
  NSPoint p = [self convertPoint:d.draggingLocation fromView:nil];
  BOOL here = self.shell && !self.offScreen && [self at:p] == SHELL_AT_OURS;
  BOOL ours = here && shell_carries(self.shell);
  [self held:here at:p];
  [self carry:ours at:p];
  return ours ? NSDragOperationCopy : NSDragOperationNone;
}
- (void)draggingExited:(id<NSDraggingInfo>)d {
  [self held:NO at:NSZeroPoint];
  [self carry:NO at:NSZeroPoint];
}
- (void)draggingEnded:(id<NSDraggingInfo>)d { [self held:NO at:NSZeroPoint]; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)d {
  NSArray* urls = Urls(d.draggingPasteboard);
  NSPoint p = [self convertPoint:d.draggingLocation fromView:nil];
  BOOL ours = self.carrying && urls.count;
  [self held:NO at:p];
  [self carry:NO at:p];
  if (!ours) return NO;
  __weak IntraView* weak = self;
  Read(urls, ^(NSArray* files) {
    [weak give:SHELL_FILES_DROP json:@{@"x" : @(p.x), @"y" : @(p.y), @"files" : files}];
    [weak step];
  });
  return YES;
}
@end
