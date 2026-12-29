// A film of the web, for the press on Play alone: a way in of its own, beside the file player's, which opens files only.
#ifndef UI_WEB_FILM_H
#define UI_WEB_FILM_H
#import <AVFoundation/AVFoundation.h>
#include <sys/socket.h>

// Where a request may go: https, to a name of the web, with no sign-in in it, on https's own port. nil when it may not.
// `from`: what sent it there, nil for the address that was written.
NSURL *ui_web_film_next(NSURL *from, NSString *to);
// Whether an address is one of the web, and not of this Mac, its network or nobody.
bool ui_web_film_public(const struct sockaddr *at);

@interface UiWebFilm : NSObject <AVAssetResourceLoaderDelegate>
// nil when the address is refused. Asks nothing yet.
- (instancetype)initWithAddress:(NSString *)address;
@property(readonly) AVURLAsset *asset;
// Whether the player has enough for now, asked on the main thread between two pieces; `goOn` has it asked again.
@property(copy) bool (^enough)(void);
- (void)goOn;
// Whether it can be had no more: some of it could not, and what else is on its way was only asked for after others failed too. The
// player never says so: its clock runs on. `moved`: it goes on from another place.
@property(readonly) bool lost;
- (void)moved;
- (void)close;
@end
#endif
