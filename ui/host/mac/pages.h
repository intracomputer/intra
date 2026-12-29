#pragma once
#import <WebKit/WebKit.h>

@class IntraView;

@interface IntraPageAt : NSObject
@property(nonatomic) uint32_t slot;
@property(nonatomic) double rev;
@property(nonatomic) unsigned seen;  // the round it was last wanted in
@property(nonatomic) NSRect shows;   // empty when nothing of it does
@property(nonatomic) NSRect full;
@property(nonatomic) CGFloat round;  // its corners at the bottom
@property(nonatomic) NSView* box;
@property(nonatomic) WKWebView* web;
@end

@interface IntraPages () <WKNavigationDelegate>
@property(nonatomic, weak, readonly) IntraView* owner;
@property(nonatomic, readonly) NSMutableArray<IntraPageAt*>* all;
// Its kind's: a new page with its web view, and its load.
- (IntraPageAt*)make;
@property(nonatomic, readonly) NSUInteger keeps;  // how many out of sight stay loaded; the others end
- (void)load:(IntraPageAt*)at from:(uint64_t)shell;
- (void)stand:(IntraPageAt*)at page:(double)page by:(double)by x:(double)x y:(double)y;  // how large; most kinds have one size
// A view of `kind`: what it keeps is in memory, its own and gone with it. No UI delegate, so it has no new window,
// no file panel, no alert, no print and no ask for the camera. `more` is its kind's.
- (WKWebView*)view:(Class)kind with:(void (^)(WKWebViewConfiguration* how))more;
// Another view in the place of the page's own, with nothing of what was there.
- (void)put:(WKWebView*)web in:(IntraPageAt*)at;
- (id)of:(WKWebView*)web;
- (void)drop:(IntraPageAt*)at;
@end

// A download, or a page the view can't show.
BOOL IntraIsFile(WKNavigationResponse* from);
