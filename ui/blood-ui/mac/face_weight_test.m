// One font file at three weights in the Mac host, read back from real Metal; run by
// pkg/ui/mac_smoke_tests.blood with a variable font, whose weights must differ, and with a plain one
// (argv[2] "same"), whose must not.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
int main(int argc, char **argv) {
    if (argc < 2) return 1;
    const uint32_t W = 160u, H = 96u;
    const uint8_t *path = (const uint8_t *)argv[1];
    const bool same = argc > 2 && strcmp(argv[2], "same") == 0;
    const char *text = "Hamburg";
    uint64_t host = blood_ui_open(W, H, (const uint8_t *)"weights", 7, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    uint8_t *px = calloc((size_t)W * H * 4u, 1u);
    if (!host || !px) return 2;
    TextRun runs[3];
    memset(runs, 0, sizeof(runs));
    float width[3];
    for (uint32_t w = 0; w < 3u; w++) {
        if (!blood_ui_font(host, 16u + w, path, strlen(argv[1]), w)) return 3;
        runs[w].rect = (blood_f32x4){ 4, 4 + 30.0f * (float)w, 150, 28 };
        runs[w].byte_len = 7u; runs[w].size_milli = 20u * 16u; runs[w].face = (uint8_t)(16u + w);
        runs[w].rgba[0] = runs[w].rgba[1] = runs[w].rgba[2] = runs[w].rgba[3] = 255u;
        width[w] = blood_ui_measure_text(host, (const uint8_t *)text, 7, 20.0f, w, path, strlen(argv[1]));
    }
    blood_ui_present_frame(host, NULL, 0, NULL, 0, NULL, 0, runs, 3, (const uint8_t *)text, 7, NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    if (blood_ui_read_pixels(host, px, (uint64_t)W * H * 4u) != (uint64_t)W * H * 4u) return 4;
    uint64_t ink[3] = { 0, 0, 0 };
    for (uint32_t y = 4; y < 94; y++) {
        for (uint32_t x = 0; x < W; x++) ink[(y - 4u) / 30u] += px[((size_t)y * W + x) * 4u + 3u];
    }
    fprintf(stderr, "ink %llu %llu %llu, width %.2f %.2f %.2f\n", ink[0], ink[1], ink[2], width[0], width[1], width[2]);
    blood_ui_close(host);
    free(px);
    const bool rises = ink[0] > 0u && ink[1] * 100u > ink[0] * 103u && ink[2] * 100u > ink[1] * 103u && width[2] > width[0];
    const bool equal = ink[0] > 0u && ink[0] == ink[1] && ink[1] == ink[2] && width[0] == width[2];
    return (same ? equal : rises) ? 0 : 5;
}
