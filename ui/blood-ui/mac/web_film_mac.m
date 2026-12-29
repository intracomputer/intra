// A film of the web. AVFoundation is never given its address: it asks this file for bytes, and each request is made here. The
// name is looked up, every address it has must be one of the web, and the connection goes to the address that was checked, held to
// the certificate of the name; so a second answer of the name server changes nothing. A redirect starts over from the first check.
// It sends no cookie, sign-in or referrer, and keeps nothing: what comes goes to the player and to no file. It is fetched a piece at a
// time, and no more of it than the player has use for: AVFoundation takes in all it is given, however long the film.
#if !__has_feature(objc_arc)
#error "pkg/ui/mac requires -fobjc-arc"
#endif
#import <CoreFoundation/CoreFoundation.h>
#import <Network/Network.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <arpa/inet.h>
#include <netdb.h>
#include <netinet/in.h>
#include "web_film.h"

enum { HOPS = 5, TRIES = 2, MISSES = 2, AT_ONCE = 8 * 1024 * 1024, WHOLE_MOST = 64 * 1024 * 1024, HEAD_MOST = 64 * 1024, PIECE = 256 * 1024, WAIT_S = 20, ANSWER_S = 5 };

static bool within(uint32_t at, uint32_t net, int bits) { return (at >> (32 - bits)) == (net >> (32 - bits)); }

static bool public_v4(uint32_t a) {
    static const struct { uint32_t net; int bits; } no[] = {
        {0x00000000, 8}, {0x0A000000, 8}, {0x64400000, 10}, {0x7F000000, 8}, {0xA9FE0000, 16}, {0xAC100000, 12}, {0xC0000000, 24},
        {0xC0000200, 24}, {0xC0586300, 24}, {0xC0A80000, 16}, {0xC6120000, 15}, {0xC6336400, 24}, {0xCB007100, 24}, {0xE0000000, 4}, {0xF0000000, 4},
    };
    for (size_t i = 0; i < sizeof no / sizeof *no; i++) if (within(a, no[i].net, no[i].bits)) return false;
    return true;
}

bool ui_web_film_public(const struct sockaddr *at) {
    if (at->sa_family == AF_INET) return public_v4(ntohl(((const struct sockaddr_in *)(const void *)at)->sin_addr.s_addr));
    if (at->sa_family != AF_INET6) return false;
    const uint8_t *b = ((const struct sockaddr_in6 *)(const void *)at)->sin6_addr.s6_addr;
    // A network without the older kind writes its addresses into 64:ff9b::/96.
    static const uint8_t older[12] = {0x00, 0x64, 0xff, 0x9b};
    if (memcmp(b, older, sizeof older) == 0) return public_v4((uint32_t)b[12] << 24 | (uint32_t)b[13] << 16 | (uint32_t)b[14] << 8 | b[15]);
    // Only what is given out for the web, 2000::/3, and of it not what stands for an address of the older kind or for nobody.
    if ((b[0] & 0xE0) != 0x20) return false;
    bool teredo_or_docs = b[0] == 0x20 && b[1] == 0x01 && ((b[2] == 0 && b[3] == 0) || (b[2] == 0x0d && b[3] == 0xb8));
    bool six_to_four = b[0] == 0x20 && b[1] == 0x02;
    return !teredo_or_docs && !six_to_four;
}

// Whether a host is a plain name or an address in numbers. The name that is looked up and the one that is sent are then the same: a zero
// in it would end the first and not the second.
static bool plain_host(NSString *host) {
    bool numbers = [host containsString:@":"];
    NSCharacterSet *odd = [NSCharacterSet characterSetWithCharactersInString:numbers ? @"abcdef0123456789:." : @"abcdefghijklmnopqrstuvwxyz0123456789-."].invertedSet;
    return host.length > 0 && [host rangeOfCharacterFromSet:odd].length == 0;
}

NSURL *ui_web_film_next(NSURL *from, NSString *to) {
    if (to.length == 0) return nil;
    NSURL *url = [NSURL URLWithString:to relativeToURL:from].absoluteURL;
    NSString *host = url.host.lowercaseString;
    while ([host hasSuffix:@"."]) host = [host substringToIndex:host.length - 1];
    if (![url.scheme.lowercaseString isEqualToString:@"https"] || !plain_host(host) || url.user || url.password) return nil;
    if (url.port && url.port.intValue != 443) return nil;
    if ([host isEqualToString:@"localhost"] || [host hasSuffix:@".localhost"] || [host isEqualToString:@"local"] || [host hasSuffix:@".local"]) return nil;
    return url;
}

// One request of the player's, through its redirects.
@interface UiWebAsk : NSObject {
@public
    AVAssetResourceLoadingRequest *of;
    NSURL *url;
    int hops, tries;           // `tries`: how often this piece was asked for once more
    long long from, end;       // the bytes it still wants
    long long want, got;       // of them, those of the piece on its way
    uint64_t heard;            // counts what came, for the one that waits
    NSMutableArray<nw_endpoint_t> *ways; // the addresses of its host that were not tried yet, every one of them checked
    nw_connection_t line;
    CFHTTPMessageRef head;
    bool headed, over, held;   // `held`: the player has enough for now
    bool late;                 // asked for after others failed: whether it can be had is not waited for
}
@end
@implementation UiWebAsk
- (void)dealloc { if (head) CFRelease(head); }
@end

@implementation UiWebFilm {
    dispatch_queue_t _queue; // everything below is touched on it alone
    NSURL *_address;
    _Atomic bool _lost; // read on the main thread
    bool _came;         // some of it came: it can be had from there
    int _misses;        // how many it was asked for could not be had, since the last that came
    NSMutableArray<UiWebAsk *> *_asks;
    bool _closed;
}

- (instancetype)initWithAddress:(NSString *)address {
    if (!(self = [super init])) return nil;
    _address = ui_web_film_next(nil, address);
    if (!_address) return nil;
    _queue = dispatch_queue_create("web film", DISPATCH_QUEUE_SERIAL);
    _asks = [NSMutableArray new];
    // The player is told no address of the web, so it can ask for none.
    _asset = [AVURLAsset URLAssetWithURL:[NSURL URLWithString:@"intra-film://film/"] options:@{AVURLAssetReferenceRestrictionsKey: @(AVAssetReferenceRestrictionForbidAll)}];
    [_asset.resourceLoader setDelegate:self queue:_queue];
    return self;
}

- (void)close {
    dispatch_async(_queue, ^{
        self->_closed = true;
        for (UiWebAsk *a in self->_asks.copy) [self end:a well:false];
    });
}

- (BOOL)resourceLoader:(AVAssetResourceLoader *)loader shouldWaitForLoadingOfRequestedResource:(AVAssetResourceLoadingRequest *)request {
    (void)loader;
    if (_closed || ![request.request.URL isEqual:_asset.URL]) return NO;
    UiWebAsk *a = [UiWebAsk new];
    AVAssetResourceLoadingDataRequest *data = request.dataRequest;
    a->of = request;
    a->from = data ? data.requestedOffset : 0;
    a->end = !data ? 0 : data.requestsAllDataToEndOfResource ? LLONG_MAX : a->from + data.requestedLength;
    // After each that fails the player asks at once for some a little further on, for as long as it plays.
    a->late = _misses >= MISSES;
    [_asks addObject:a];
    [self tell];
    [self go:a to:_address];
    return YES;
}

// The next piece, once the player has use for it.
- (void)next:(UiWebAsk *)a {
    bool (^enough)(void) = self.enough;
    if (!enough) { a->hops = 0; [self go:a to:_address]; return; }
    a->held = true;
    dispatch_async(dispatch_get_main_queue(), ^{
        bool rests = enough();
        dispatch_async(self->_queue, ^{
            if (a->over || !a->held || rests) return;
            a->held = false;
            a->hops = 0;
            [self go:a to:self->_address];
        });
    });
}

- (bool)lost { return _lost; }

- (void)tell {
    bool waits = false;
    for (UiWebAsk *a in _asks) waits = waits || !a->late;
    _lost = _misses > 0 && !waits;
}

// Some of it came, or another part of it is wanted: what could not be had before says nothing any more.
- (void)forget {
    if (_misses == 0) return;
    _misses = 0;
    for (UiWebAsk *a in _asks) a->late = false;
    [self tell];
}

- (void)moved { dispatch_async(_queue, ^{ [self forget]; }); }

- (void)goOn {
    dispatch_async(_queue, ^{ for (UiWebAsk *a in self->_asks.copy) if (a->held) [self next:a]; });
}

- (void)resourceLoader:(AVAssetResourceLoader *)loader didCancelLoadingRequest:(AVAssetResourceLoadingRequest *)request {
    (void)loader;
    for (UiWebAsk *a in _asks.copy) if (a->of == request) [self end:a well:false];
}

- (void)hangUp:(UiWebAsk *)a {
    if (a->line) nw_connection_cancel(a->line);
    a->line = nil;
    if (a->head) CFRelease(a->head);
    a->head = NULL;
    a->headed = false;
}

- (void)end:(UiWebAsk *)a well:(bool)well {
    if (a->over) return;
    // A line that breaks off under a film that came is not the end of it: from there on it is asked for again, by every check.
    if (!well && _came && !_closed && !a->of.cancelled && a->tries < TRIES) {
        a->tries++;
        if (a->headed) a->from += a->got;
        a->got = a->hops = 0;
        [self hangUp:a];
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC / 2), _queue, ^{ if (!a->over) [self go:a to:self->_address]; });
        return;
    }
    a->over = true;
    [self hangUp:a];
    [_asks removeObject:a];
    bool gone = a->of.cancelled || a->of.finished;
    if (!well && !gone) _misses++;
    [self tell];
    if (gone) return;
    if (well) [a->of finishLoading];
    else [a->of finishLoadingWithError:[NSError errorWithDomain:NSURLErrorDomain code:NSURLErrorCannotLoadFromNetwork userInfo:nil]];
}

// Looks the name up and goes there, when every address it has is one of the web. `url` came through ui_web_film_next.
- (void)go:(UiWebAsk *)a to:(NSURL *)url {
    if (!url || a->hops++ > HOPS) { [self end:a well:false]; return; }
    a->url = url;
    NSString *host = url.host;
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
        struct addrinfo as = {.ai_family = AF_UNSPEC, .ai_socktype = SOCK_STREAM}, *all = NULL;
        NSMutableArray<nw_endpoint_t> *ways = [NSMutableArray new];
        if (getaddrinfo(host.UTF8String, "443", &as, &all) == 0 && all) {
            bool every = true;
            for (struct addrinfo *one = all; one; one = one->ai_next) every = every && ui_web_film_public(one->ai_addr);
            for (struct addrinfo *one = every ? all : NULL; one; one = one->ai_next) [ways addObject:nw_endpoint_create_address(one->ai_addr)];
        }
        if (all) freeaddrinfo(all);
        dispatch_async(self->_queue, ^{
            if (a->over) return;
            a->ways = ways;
            [self ask:a];
        });
    });
}

// Goes to the next of its addresses; there is none left when nobody answered, or when one was not to be asked.
- (void)ask:(UiWebAsk *)a {
    [self hangUp:a];
    nw_endpoint_t to = a->ways.firstObject;
    if (!to) { [self end:a well:false]; return; }
    [a->ways removeObjectAtIndex:0];
    const char *host = a->url.host.UTF8String;
    nw_parameters_t how = nw_parameters_create_secure_tcp(^(nw_protocol_options_t tls) {
        sec_protocol_options_t o = nw_tls_copy_sec_protocol_options(tls);
        sec_protocol_options_set_tls_server_name(o, host);
        sec_protocol_options_set_min_tls_protocol_version(o, tls_protocol_version_TLSv12);
        sec_protocol_options_add_tls_application_protocol(o, "http/1.1");
        sec_protocol_options_set_tls_resumption_enabled(o, false);
    }, NW_PARAMETERS_DEFAULT_CONFIGURATION);
    // Straight to that address where it can. A proxy that is used all the same is given the address, not a name to look up.
    nw_parameters_set_prefer_no_proxy(how, true);
    nw_connection_t line = nw_connection_create(to, how);
    a->line = line;
    a->head = CFHTTPMessageCreateEmpty(NULL, false);
    nw_connection_set_queue(line, _queue);
    nw_connection_set_state_changed_handler(line, ^(nw_connection_state_t is, nw_error_t why) {
        (void)why;
        if (a->line != line) return;
        if (is == nw_connection_state_ready) { a->ways = nil; [self send:a]; }
        else if (is == nw_connection_state_failed || is == nw_connection_state_waiting) { if (a->ways) [self ask:a]; else [self end:a well:false]; }
    });
    nw_connection_start(line);
    [self watch:a on:line since:a->heard];
}

// Goes on from an address that does not answer, and ends one that hears nothing for a while.
- (void)watch:(UiWebAsk *)a on:(nw_connection_t)line since:(uint64_t)heard {
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (a->ways ? ANSWER_S : WAIT_S) * (int64_t)NSEC_PER_SEC), _queue, ^{
        if (a->over || a->line != line) return;
        if (a->heard != heard) [self watch:a on:line since:a->heard];
        else if (a->ways) [self ask:a];
        else [self end:a well:false];
    });
}

- (void)send:(UiWebAsk *)a {
    NSURLComponents *of = [NSURLComponents componentsWithURL:a->url resolvingAgainstBaseURL:NO];
    NSString *path = of.percentEncodedPath.length ? of.percentEncodedPath : @"/";
    if (of.percentEncodedQuery) path = [NSString stringWithFormat:@"%@?%@", path, of.percentEncodedQuery];
    NSString *host = [a->url.host containsString:@":"] ? [NSString stringWithFormat:@"[%@]", a->url.host] : a->url.host;
    a->want = MIN(a->end - a->from, AT_ONCE);
    NSString *to = [NSString stringWithFormat:@"%lld", a->from + MAX(a->want, 1) - 1];
    NSString *words = [NSString stringWithFormat:@"GET %@ HTTP/1.1\r\nHost: %@\r\nRange: bytes=%lld-%@\r\nAccept: video/*, audio/*\r\nAccept-Encoding: identity\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n", path, host, a->from, to];
    NSData *bytes = [words dataUsingEncoding:NSUTF8StringEncoding];
    dispatch_data_t out = dispatch_data_create(bytes.bytes, bytes.length, _queue, DISPATCH_DATA_DESTRUCTOR_DEFAULT);
    nw_connection_t line = a->line;
    nw_connection_send(line, out, NW_CONNECTION_DEFAULT_MESSAGE_CONTEXT, true, ^(nw_error_t why) { if (why && a->line == line) [self end:a well:false]; });
    [self hear:a on:line];
}

- (void)hear:(UiWebAsk *)a on:(nw_connection_t)line {
    nw_connection_receive(line, 1, PIECE, ^(dispatch_data_t came, nw_content_context_t about, bool last, nw_error_t why) {
        (void)about;
        if (a->over || a->line != line) return;
        a->heard++;
        if (came && ![self take:a bytes:(NSData *)came]) return;
        // The answer ended before all that was promised.
        if (last || why) [self end:a well:false]; else [self hear:a on:line];
    });
}

// False once this line is done with.
- (bool)take:(UiWebAsk *)a bytes:(NSData *)came {
    if (!a->headed) {
        __block bool read = true;
        [came enumerateByteRangesUsingBlock:^(const void *at, NSRange range, BOOL *stop) {
            read = CFHTTPMessageAppendBytes(a->head, at, (CFIndex)range.length);
            *stop = !read;
        }];
        // Asked for its body too early, a message takes its header for whole.
        bool whole = read && CFHTTPMessageIsHeaderComplete(a->head);
        NSData *sofar = whole ? CFBridgingRelease(CFHTTPMessageCopyBody(a->head)) : nil;
        a->got += (long long)came.length - (whole ? (long long)sofar.length : 0);
        if (!read || a->got > HEAD_MOST) { [self end:a well:false]; return false; }
        if (!whole) return true;
        a->got = 0;
        a->headed = true;
        if (![self readHead:a]) return false;
        came = sofar;
    }
    AVAssetResourceLoadingDataRequest *data = a->of.dataRequest;
    long long left = a->want - a->got;
    if (came.length > 0 && left > 0) {
        NSData *part = (long long)came.length > left ? [came subdataWithRange:NSMakeRange(0, (NSUInteger)left)] : came;
        [data respondWithData:part];
        _came = true;
        [self forget];
        a->got += (long long)part.length;
    }
    if (a->got < a->want) return true;
    a->from += a->got;
    a->got = a->tries = 0;
    if (a->from >= a->end) { [self end:a well:true]; return false; }
    [self hangUp:a];
    [self next:a];
    return false;
}

static NSString *said(UiWebAsk *a, CFStringRef name) { return CFBridgingRelease(CFHTTPMessageCopyHeaderFieldValue(a->head, name)); }

static bool count(NSString *words, long long *out) {
    if (words.length == 0 || words.length > 18 || [words rangeOfCharacterFromSet:[NSCharacterSet characterSetWithCharactersInString:@"0123456789"].invertedSet].length) return false;
    *out = words.longLongValue;
    return true;
}

// The kind of film an answer says it is; nil for a list of other addresses, a page, or anything else.
static NSString *film_kind(NSString *type, NSURL *url) {
    NSString *mime = [[type componentsSeparatedByString:@";"][0] stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet].lowercaseString;
    UTType *kind = mime.length == 0 || [mime isEqualToString:@"application/octet-stream"] ? [UTType typeWithFilenameExtension:url.pathExtension] : [UTType typeWithMIMEType:mime];
    return [kind conformsToType:UTTypeAudiovisualContent] ? kind.identifier : nil;
}

- (bool)readHead:(UiWebAsk *)a {
    CFIndex status = CFHTTPMessageGetResponseStatusCode(a->head);
    if (status == 301 || status == 302 || status == 303 || status == 307 || status == 308) {
        NSURL *next = ui_web_film_next(a->url, said(a, CFSTR("Location")));
        [self hangUp:a];
        a->got = 0;
        [self go:a to:next];
        return false;
    }
    NSString *packed = said(a, CFSTR("Content-Encoding"));
    NSString *kind = film_kind(said(a, CFSTR("Content-Type")) ?: @"", a->url);
    long long length = 0, whole = 0, first = 0;
    bool ok = (status == 200 || status == 206) && kind && !said(a, CFSTR("Transfer-Encoding")) && (!packed || [packed.lowercaseString isEqualToString:@"identity"]) && count(said(a, CFSTR("Content-Length")), &length) && length > 0;
    if (ok && status == 206) {
        // bytes 0-1/1234
        NSString *range = said(a, CFSTR("Content-Range"));
        NSArray<NSString *> *halves = [range hasPrefix:@"bytes "] ? [[range substringFromIndex:6] componentsSeparatedByString:@"/"] : @[];
        ok = halves.count == 2 && count(halves[1], &whole) && count([halves[0] componentsSeparatedByString:@"-"][0], &first) && first == a->from && length <= whole - first;
    } else if (ok) {
        // The whole of it, though a part was asked for: it comes at once or not at all.
        whole = length;
        ok = a->from == 0 && whole <= WHOLE_MOST;
    }
    if (!ok) { [self end:a well:false]; return false; }
    AVAssetResourceLoadingContentInformationRequest *about = a->of.contentInformationRequest;
    about.contentType = kind;
    about.contentLength = whole;
    about.byteRangeAccessSupported = status == 206;
    a->end = MIN(a->end, whole);
    a->want = status == 200 ? a->end : MIN(a->want, length);
    return true;
}
@end
