// A movie played by its own clock into a real Metal slot, with no window; run by mac_smoke_tests.blood with a
// half-second one.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include "mac/ui_abi.h"

static void ready(void *calls) { (*(int *)calls)++; }

// Turns the main loop until the movie is at `want`, or for four seconds. Adds up its new frames.
static uint64_t until(void *movie, uint64_t want, int *frames, float out[4]) {
    uint64_t is = 0;
    for (int i = 0; i < 400; i++) {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.01, false);
        is = ui_movie_state(movie, 0, out);
        if (is & UI_MOVIE_FRESH) (*frames)++;
        if (is & want) break;
    }
    return is;
}

int main(int argc, char **argv) {
    if (argc < 2) return 1;
    const uint8_t *src = (const uint8_t *)argv[1];
    @autoreleasepool {
        UiMetal *m = ui_metal_create(NULL, 64, 32, 1.0f, true);
        if (!m) return 2;
        int calls = 0, frames = 0;
        float at[4] = {0};
        void *movie = ui_movie_open(m, 1, src, strlen(argv[1]), true, ready, &calls);
        if (!movie) return 3;
        if (!(until(movie, UI_MOVIE_HERE, &frames, at) & UI_MOVIE_HERE) || at[0] != 64.0f || at[1] != 32.0f || frames != 1) return 4;
        // It stands still, and asks for nothing.
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.1, false);
        const int still = calls;
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.2, false);
        if (calls != still) return 5;
        for (int turn = 0; turn < 2; turn++) {
            frames = 0;
            ui_movie_play(movie, true, -1.0);
            if (!(until(movie, UI_MOVIE_ENDED, &frames, at) & UI_MOVIE_ENDED)) return 6;
            fprintf(stderr, "turn %d: %d frames, %d calls, at %.2f of %.2f\n", turn, frames, calls, at[2], at[3]);
            if (frames < 3 || at[3] < 0.45f || at[3] > 0.55f) return 7;
            ui_movie_play(movie, false, -1.0);
        }
        ui_movie_close(movie);
        const int closed = calls;
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.1, false);
        if (calls != closed) return 8;
        movie = ui_movie_open(m, 1, (const uint8_t *)"/etc/hosts", 10, true, ready, &calls);
        if (!(until(movie, UI_MOVIE_FAILED, &frames, at) & UI_MOVIE_FAILED)) return 9;
        ui_movie_close(movie);
        ui_metal_destroy(m);
    }
    return 0;
}
