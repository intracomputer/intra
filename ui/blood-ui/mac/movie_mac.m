// Movies in external texture slots: a file on this Mac, or one of the web (web_film_mac.m), played by AVPlayer, without its sound until it is asked for, each new
// frame bound as it is, with no copy. With no window it goes by the clock it is asked with: the frame it stands on is read at once.
#if !__has_feature(objc_arc)
#error "pkg/ui/mac requires -fobjc-arc"
#endif
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <QuartzCore/QuartzCore.h>
#include <math.h>
#include "ui_abi.h"
#include "web_film.h"

@interface UiMovie : NSObject {
@public
    UiMetal *metal;
    uint32_t slot;
    void (*ready)(void *);
    void *ctx;
    UiWebFilm *web; // what asks for one of the web
    AVURLAsset *asset; // nil for one of the web with no window
    AVPlayer *player; // nil with no window
    AVPlayerItemVideoOutput *frames;
    dispatch_source_t tick;
    bool ticking, playing, pictured, failed, ended, told, stale, sounds, waits;
    double still_at;
    double dry; // since when it has nothing to go on with and none is on its way; 0 while it has
    double to; // where it is on its way to; below 0 once it is there
    long tenth; // the last tenth of a second it told of; -1 before it knows how long it is
    uint64_t since; // the millisecond after it last moved, for one with no player; 0 before it does
    float w, h, duration;
}
@end
@implementation UiMovie
@end

#define STOCK_S 30.0
#define DRY_S 1.0

static NSURL *movie_file(const uint8_t *src, uint64_t len) {
    NSString *name = [[NSString alloc] initWithBytes:src length:(NSUInteger)len encoding:NSUTF8StringEncoding];
    NSURL *url = [name.lowercaseString hasPrefix:@"file://"] ? [NSURL URLWithString:name] : name.absolutePath ? [NSURL fileURLWithPath:name] : nil;
    NSNumber *regular = nil;
    if (!url.fileURL || ![url.URLByResolvingSymlinksInPath getResourceValue:&regular forKey:NSURLIsRegularFileKey error:NULL]) return nil;
    return regular.boolValue ? url : nil;
}

CGImageRef ui_movie_first_frame(CFURLRef url, uint32_t side) {
    NSNumber *regular = nil;
    if (![((__bridge NSURL *)url).URLByResolvingSymlinksInPath getResourceValue:&regular forKey:NSURLIsRegularFileKey error:NULL] || !regular.boolValue) return NULL;
    // It reads that file and nothing it names.
    AVURLAsset *asset = [AVURLAsset URLAssetWithURL:(__bridge NSURL *)url options:@{AVURLAssetReferenceRestrictionsKey: @(AVAssetReferenceRestrictionForbidAll)}];
    AVAssetImageGenerator *from = [AVAssetImageGenerator assetImageGeneratorWithAsset:asset];
    from.appliesPreferredTrackTransform = YES;
    from.maximumSize = CGSizeMake(side, side);
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    CGImageRef still = [from copyCGImageAtTime:kCMTimeZero actualTime:NULL error:NULL];
#pragma clang diagnostic pop
    return still;
}

// How large it is, the way up it was filmed, from the file's own index: said before its first frame is here.
static void movie_shape(UiMovie *v) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    AVAssetTrack *track = [v->asset tracksWithMediaType:AVMediaTypeVideo].firstObject;
    CGSize of = CGSizeApplyAffineTransform(track.naturalSize, track.preferredTransform);
#pragma clang diagnostic pop
    v->w = (float)fabs(of.width);
    v->h = (float)fabs(of.height);
}

static bool movie_new_frame(UiMovie *v) {
    return v->frames && [v->frames hasNewPixelBufferForItemTime:[v->frames itemTimeForHostTime:CACurrentMediaTime()]];
}

static void movie_tick(UiMovie *v, bool on) {
    if (!v->tick || v->ticking == on) return;
    v->ticking = on;
    if (on) dispatch_resume(v->tick); else dispatch_suspend(v->tick);
}

static bool movie_has(UiMovie *v, double ahead);
static double movie_time(UiMovie *v) {
    double at = v->to >= 0.0 ? v->to : CMTimeGetSeconds(v->player.currentTime);
    return isfinite(at) ? fmax(at, 0.0) : 0.0;
}

// Looks at the player: whether it failed, ended, or stands on another frame than the one shown.
static void movie_look(UiMovie *v) {
    AVPlayerItem *item = v->player.currentItem;
    if (item.status == AVPlayerItemStatusFailed) v->failed = true;
    // One of the web plays what it has, though no more of it can be had. Moved to another place, it takes a moment to ask for that.
    double now = CACurrentMediaTime();
    bool dry = v->web.lost && v->pictured && movie_time(v) < v->duration - 0.5 && !movie_has(v, 0.1);
    v->dry = !dry ? 0.0 : v->dry > 0.0 ? v->dry : now;
    if (dry && now - v->dry >= DRY_S) {
        v->failed = true;
        [v->player pause];
    }
    if (item.status == AVPlayerItemStatusReadyToPlay) {
        double all = CMTimeGetSeconds(item.duration);
        v->duration = isfinite(all) ? (float)all : 0.0f;
        if (!v->sounds) for (AVPlayerItemTrack *t in item.tracks) if ([t.assetTrack.mediaType isEqualToString:AVMediaTypeAudio]) v->sounds = true;
        if (v->playing && v->player.rate == 0.0f && all > 0.0 && CMTimeGetSeconds(item.currentTime) >= all - 0.05) {
            v->playing = false;
            v->ended = true;
        }
    }
    // It may have use for more by now.
    if (v->web && v->playing && (long)floor(movie_time(v)) != (long)floor(v->tenth / 10.0)) [v->web goOn];
    // How long it is, and each tenth of a second, though it has no frame to show.
    long tenth = item.status == AVPlayerItemStatusReadyToPlay ? (long)floor(movie_time(v) * 10.0) : -1;
    bool waits = v->playing && v->player.timeControlStatus == AVPlayerTimeControlStatusWaitingToPlayAtSpecifiedRate;
    bool moved = tenth != v->tenth || waits != v->waits;
    v->tenth = tenth;
    v->waits = waits;
    if (((v->failed || v->ended) && !v->told) || moved || movie_new_frame(v)) v->ready(v->ctx);
    if (v->failed || v->ended) v->told = true;
    // A sound has no picture to wait for.
    bool sound = item.status == AVPlayerItemStatusReadyToPlay && item.presentationSize.width <= 0.0;
    // Its first frame can come before how long it is.
    if (v->failed || (!v->playing && tenth >= 0 && (sound || (v->pictured && !v->stale)))) movie_tick(v, false);
}

// Turned the way up it was filmed: the frames themselves lie as the camera held them.
static void movie_turn(UiMovie *v, AVPlayerItem *item) {
    AVURLAsset *asset = v->asset;
    [asset loadTracksWithMediaType:AVMediaTypeVideo completionHandler:^(NSArray<AVAssetTrack *> *tracks, NSError *error) {
        (void)error;
        if (tracks.count == 0 || CGAffineTransformIsIdentity(tracks[0].preferredTransform)) return;
        [AVVideoComposition videoCompositionWithPropertiesOfAsset:asset completionHandler:^(AVVideoComposition *as, NSError *why) {
            (void)why;
            if (as) dispatch_async(dispatch_get_main_queue(), ^{ item.videoComposition = as; });
        }];
    }];
}

// The frame at `v->still_at`, read and bound at once.
static void movie_still(UiMovie *v) {
    if (!v->asset) return;
    AVAssetImageGenerator *from = [AVAssetImageGenerator assetImageGeneratorWithAsset:v->asset];
    from.appliesPreferredTrackTransform = YES;
    from.requestedTimeToleranceBefore = from.requestedTimeToleranceAfter = kCMTimeZero;
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    double all = CMTimeGetSeconds(v->asset.duration);
    v->duration = isfinite(all) ? (float)all : 0.0f;
    v->sounds = [v->asset tracksWithMediaType:AVMediaTypeAudio].count > 0;
    bool sound = v->sounds && [v->asset tracksWithMediaType:AVMediaTypeVideo].count == 0;
    CGImageRef still = sound ? NULL : [from copyCGImageAtTime:CMTimeMakeWithSeconds(v->still_at, 600) actualTime:NULL error:NULL];
#pragma clang diagnostic pop
    size_t w = still ? CGImageGetWidth(still) : 0, h = still ? CGImageGetHeight(still) : 0;
    uint8_t *px = w && h && w <= 16384 && h <= 16384 ? calloc(h, w * 4u) : NULL;
    CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef to = px && cs ? CGBitmapContextCreate(px, w, h, 8, w * 4u, cs, (CGBitmapInfo)(kCGBitmapByteOrder32Big | kCGImageAlphaPremultipliedLast)) : NULL;
    if (to) {
        CGContextDrawImage(to, CGRectMake(0, 0, w, h), still);
        CGContextRelease(to);
        if (ui_metal_upload_external(v->metal, v->slot, px, (uint64_t)w * h * 4u, (uint32_t)w, (uint32_t)h, w * 4u, PixelOrder_Rgba8)) {
            v->pictured = v->stale = true;
            v->w = (float)w;
            v->h = (float)h;
        }
    }
    if (cs) CGColorSpaceRelease(cs);
    if (still) CGImageRelease(still);
    free(px);
    if (!v->pictured && !sound) v->failed = true;
}

// Whether `ahead` seconds of it lie ready from where it stands.
static bool movie_has(UiMovie *v, double ahead) {
    AVPlayerItem *item = v->player.currentItem;
    double at = movie_time(v);
    for (NSValue *some in item.loadedTimeRanges) {
        CMTimeRange r = some.CMTimeRangeValue;
        double from = CMTimeGetSeconds(r.start), to = CMTimeGetSeconds(CMTimeRangeGetEnd(r));
        if (from <= at + 0.5 && to >= at + ahead) return true;
    }
    return false;
}

static UiMovie *movie_new(UiMetal *m, uint32_t slot, void (*ready)(void *), void *ctx) {
    UiMovie *v = [UiMovie new];
    v->metal = m;
    v->slot = slot;
    v->ready = ready;
    v->ctx = ctx;
    v->to = -1.0;
    v->tenth = -1;
    return v;
}

// Has a player go through `v->asset`.
static void movie_live(UiMovie *v) {
    AVPlayerItem *item = [AVPlayerItem playerItemWithAsset:v->asset];
    v->frames = [[AVPlayerItemVideoOutput alloc] initWithPixelBufferAttributes:@{
        (__bridge NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
        (__bridge NSString *)kCVPixelBufferIOSurfacePropertiesKey: @{},
        (__bridge NSString *)kCVPixelBufferMetalCompatibilityKey: @YES,
    }];
    [item addOutput:v->frames];
    movie_turn(v, item);
    // Of one of the web, no more is asked for than half a minute ahead.
    if (v->web) item.preferredForwardBufferDuration = STOCK_S;
    v->player = [AVPlayer playerWithPlayerItem:item];
    v->player.muted = YES;
    v->player.actionAtItemEnd = AVPlayerActionAtItemEndPause;
    v->tick = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
    dispatch_source_set_timer(v->tick, DISPATCH_TIME_NOW, NSEC_PER_SEC / 60, NSEC_PER_MSEC);
    __weak UiMovie *weak = v;
    dispatch_source_set_event_handler(v->tick, ^{
        UiMovie *own = weak;
        if (own && own->ticking) movie_look(own);
    });
    movie_tick(v, true);
}

void *ui_movie_open(UiMetal *m, uint32_t slot, const uint8_t *src, uint64_t len, bool live, void (*ready)(void *), void *ctx) {
    if (!m || !src || len == 0 || slot == 0 || slot > UI_MAX_EXTERNAL) return NULL;
    UiMovie *v = movie_new(m, slot, ready, ctx);
    NSURL *url = movie_file(src, len);
    if (!url) {
        v->failed = v->told = true;
        return (void *)CFBridgingRetain(v);
    }
    // It reads that file and nothing it names.
    v->asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetReferenceRestrictionsKey: @(AVAssetReferenceRestrictionForbidAll)}];
    movie_shape(v);
    if (live) movie_live(v); else movie_still(v);
    return (void *)CFBridgingRetain(v);
}

void *ui_movie_open_web(UiMetal *m, uint32_t slot, const uint8_t *src, uint64_t len, bool live, void (*ready)(void *), void *ctx) {
    if (!m || !src || len == 0 || slot == 0 || slot > UI_MAX_EXTERNAL) return NULL;
    UiMovie *v = movie_new(m, slot, ready, ctx);
    v->web = [[UiWebFilm alloc] initWithAddress:[[NSString alloc] initWithBytes:src length:(NSUInteger)len encoding:NSUTF8StringEncoding]];
    if (!v->web) {
        v->failed = v->told = true;
    } else if (live) {
        v->asset = v->web.asset;
        __weak UiMovie *weak = v;
        v->web.enough = ^bool { UiMovie *own = weak; return !own || movie_has(own, STOCK_S); };
        movie_live(v);
    }
    return (void *)CFBridgingRetain(v);
}

void ui_movie_play(void *movie, uint64_t how, double seek) {
    UiMovie *v = (__bridge UiMovie *)movie;
    if (!v || v->failed) return;
    bool playing = (how & UI_MOVIE_PLAY) != 0;
    v->player.muted = (how & UI_MOVIE_LOUD) == 0;
    if (v->ended && !(seek >= 0.0)) {
        if (!playing) return;
        seek = 0.0;
    }
    v->playing = playing;
    v->ended = v->told = false;
    if (!v->player) {
        v->since = 0;
        if (seek >= 0.0) {
            v->still_at = fmin(seek, v->duration);
            movie_still(v);
        }
        return;
    }
    if (seek >= 0.0) {
        v->stale = true;
        v->to = seek;
        [v->web moved];
        __weak UiMovie *weak = v;
        [v->player seekToTime:CMTimeMakeWithSeconds(seek, 600) toleranceBefore:kCMTimeZero toleranceAfter:kCMTimeZero completionHandler:^(BOOL done) {
            // One that another took the place of is not done.
            if (done) dispatch_async(dispatch_get_main_queue(), ^{ UiMovie *own = weak; if (own && own->to == seek) own->to = -1.0; });
        }];
    }
    if (playing) [v->player play]; else [v->player pause];
    movie_tick(v, true);
}

// One with no player goes on by the time since it was last asked.
static void movie_step(UiMovie *v, uint64_t now_ms) {
    if (v->asset && v->playing && v->since > 0 && now_ms >= v->since) {
        v->still_at += (double)(now_ms + 1 - v->since) / 1000.0;
        if (v->still_at >= v->duration) {
            v->still_at = v->duration;
            v->playing = false;
            v->ended = true;
        } else {
            movie_still(v);
        }
    }
    v->since = now_ms + 1;
}

uint64_t ui_movie_state(void *movie, uint64_t now_ms, float out[4]) {
    UiMovie *v = (__bridge UiMovie *)movie;
    if (!v) return UI_MOVIE_FAILED;
    uint64_t is = 0;
    if (v->player && !v->failed) {
        CMTime at = [v->frames itemTimeForHostTime:CACurrentMediaTime()];
        CVPixelBufferRef px = [v->frames hasNewPixelBufferForItemTime:at] ? [v->frames copyPixelBufferForItemTime:at itemTimeForDisplay:NULL] : NULL;
        if (px) {
            if (ui_metal_set_external(v->metal, v->slot, ExternalSource_PixelBuffer, px, 0)) {
                is |= UI_MOVIE_FRESH;
                v->pictured = true;
                v->stale = false;
                v->w = (float)CVPixelBufferGetWidth(px);
                v->h = (float)CVPixelBufferGetHeight(px);
            }
            CVPixelBufferRelease(px);
        }
    } else if (!v->failed) {
        movie_step(v, now_ms);
        if (v->stale) is |= UI_MOVIE_FRESH;
        v->stale = false;
    }
    if (v->pictured) is |= UI_MOVIE_HERE;
    if (v->ended) is |= UI_MOVIE_ENDED;
    if (v->failed) is |= UI_MOVIE_FAILED;
    if (v->sounds) is |= UI_MOVIE_SOUNDS;
    if (v->waits || (!v->asset && v->playing)) is |= UI_MOVIE_WAITS;
    out[0] = v->w;
    out[1] = v->h;
    out[2] = v->ended ? v->duration : v->player ? (float)movie_time(v) : (float)v->still_at;
    out[3] = v->duration;
    return is;
}

void ui_movie_close(void *movie) {
    if (!movie) return;
    UiMovie *v = CFBridgingRelease(movie);
    [v->player pause];
    [v->web close];
    if (v->tick) {
        dispatch_source_cancel(v->tick);
        // A suspended source may not be let go.
        if (!v->ticking) dispatch_resume(v->tick);
        v->ticking = false;
    }
    ui_metal_clear_external(v->metal, v->slot);
}
