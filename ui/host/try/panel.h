// A panel that asks for a file (open, save) is another program's window inside ours: macOS draws it, it may ask the person
// for a permission, and no key of the driver reaches it. In a driven app none is made. The app asks as it always does, the
// panel waits unseen, and the driver answers for the person: with the files, or with Cancel as Escape does.

#pragma once
#import <AppKit/AppKit.h>
#import <objc/runtime.h>

static NSSavePanel* gPanel;  // the one that waits for its answer
static NSArray<NSURL*>* gPanelFiles;
static void (^gPanelDone)(NSModalResponse);

static inline void AnswerPanel(NSArray<NSURL*>* files) {
  void (^done)(NSModalResponse) = gPanelDone;
  gPanelFiles = files;
  gPanelDone = nil;
  // Kept until it has been read: the app asks the panel what was chosen while it is told.
  if (done) done(files.count ? NSModalResponseOK : NSModalResponseCancel);
  gPanel = nil;
}
static inline void DBeginPanel(NSSavePanel* p, SEL sel, void (^done)(NSModalResponse)) {
  if (gPanel) AnswerPanel(nil);
  gPanel = p;
  gPanelFiles = nil;
  gPanelDone = done;
}
static inline void DBeginSheet(NSSavePanel* p, SEL sel, NSWindow* on, void (^done)(NSModalResponse)) { DBeginPanel(p, sel, done); }
// It waits inside a turn, where no command of the driver is heard: nothing chosen.
static inline NSModalResponse DRunPanel(NSSavePanel* p, SEL sel) {
  fprintf(stderr, "Error: the app waits for a panel in the middle of a turn, which the driver cannot answer: it was cancelled\n");
  gPanelFiles = nil;
  return NSModalResponseCancel;
}
static inline void DCancelPanel(NSSavePanel* p, SEL sel, id sender) { if (gPanel == p) AnswerPanel(nil); }
static inline void DClosePanel(NSSavePanel* p, SEL sel) { DCancelPanel(p, sel, nil); }
static inline NSURL* DPanelURL(NSSavePanel* p, SEL sel) { return gPanelFiles.firstObject; }
static inline NSArray<NSURL*>* DPanelURLs(NSSavePanel* p, SEL sel) { return gPanelFiles ?: @[]; }

static inline void HoldPanels(void) {
  struct { SEL sel; IMP mine; } calls[] = {
    {@selector(beginWithCompletionHandler:), (IMP)DBeginPanel}, {@selector(beginSheetModalForWindow:completionHandler:), (IMP)DBeginSheet},
    {@selector(runModal), (IMP)DRunPanel}, {@selector(cancel:), (IMP)DCancelPanel}, {@selector(close), (IMP)DClosePanel},
    {@selector(URL), (IMP)DPanelURL}, {@selector(URLs), (IMP)DPanelURLs},
  };
  for (Class c in @[ NSSavePanel.class, NSOpenPanel.class ])
    for (size_t i = 0; i < sizeof calls / sizeof *calls; i++) {
      Method m = class_getInstanceMethod(c, calls[i].sel);
      if (m) class_replaceMethod(c, calls[i].sel, calls[i].mine, method_getTypeEncoding(m));
    }
}

static inline NSOpenPanel* OpenPanel(void) { return [gPanel isKindOfClass:NSOpenPanel.class] ? (NSOpenPanel*)gPanel : nil; }

// Why the Mac's own panel would not let a person choose `files`, or nil.
static inline NSString* RefuseFiles(NSArray<NSURL*>* files) {
  NSOpenPanel* open = OpenPanel();
  if (files.count > 1 && !(open && open.allowsMultipleSelection)) return @"the panel asks for one";
  for (NSURL* file in files) {
    BOOL folder = NO;
    if (!open) continue;
    if (![NSFileManager.defaultManager fileExistsAtPath:file.path isDirectory:&folder]) return [NSString stringWithFormat:@"there is no %@", file.path];
    if (folder && !open.canChooseDirectories) return @"the panel asks for files, and that is a folder";
    if (!folder && !open.canChooseFiles) return @"the panel asks for a folder, and that is a file";
  }
  return nil;
}

static inline NSString* TellPanel(void) {
  if (!gPanel) return @"none";
  NSOpenPanel* open = OpenPanel();
  if (!open) return [NSString stringWithFormat:@"save, named %@", gPanel.nameFieldStringValue];
  return [NSString stringWithFormat:@"open, %@%@", open.canChooseDirectories ? open.canChooseFiles ? @"files or folders" : @"folders" : @"files", open.allowsMultipleSelection ? @", several" : @", one"];
}
