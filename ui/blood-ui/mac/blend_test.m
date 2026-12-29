// What a see-through color weighs in the Mac host, read back from real Metal: built once for each
// UI_BLEND_SRGB and run by pkg/ui/mac_smoke_tests.blood.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
static float lin(int c) { float s = (float)c / 255.0f; return s <= 0.04045f ? s / 12.92f : powf((s + 0.055f) / 1.055f, 2.4f); }
static QuadInst box(float x, float y, float w, float h, int c, float a) {
    QuadInst q; memset(&q, 0, sizeof(q));
    q.rect = (blood_f32x4){ x, y, w, h };
    _Float16 v = (_Float16)(lin(c) * a);
    q.fill = (blood_f16x4){ v, v, v, (_Float16)a };
    return q;
}
int main(void) {
    const uint32_t W = 128u, H = 64u;
    uint64_t host = blood_ui_open(W, H, (const uint8_t *)"blend", 5, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    if (!host) return 1;
    uint8_t *px = calloc((size_t)W * H * 4u, 1u);
    // A grey ground with white and black washes, a see-through box on nothing, and text.
    QuadInst quads[5] = { box(0, 0, 96, 64, 28, 1), box(8, 8, 16, 16, 255, 0.08f), box(32, 8, 16, 16, 0, 0.4f), box(56, 8, 16, 16, 200, 0.5f), box(104, 8, 16, 16, 255, 0.5f) };
    const char *text = "Hill";
    TextRun t; memset(&t, 0, sizeof(t));
    t.rect = (blood_f32x4){ 8, 32, 80, 24 }; t.byte_len = 4u; t.size_milli = 18u * 16u;
    t.rgba[0] = t.rgba[1] = t.rgba[2] = 200u; t.rgba[3] = 128u;
    blood_ui_present_frame(host, quads, 5, NULL, 0, NULL, 0, &t, 1, (const uint8_t *)text, 4, NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    if (blood_ui_read_pixels(host, px, (uint64_t)W * H * 4u) != (uint64_t)W * H * 4u) return 2;
#define AT(x, y) px[((size_t)(y) * W + (x)) * 4u]
    int peak = 0;
    for (uint32_t y = 32; y < 56; y++) for (uint32_t x = 8; x < 88; x++) if (AT(x, y) > peak) peak = AT(x, y);
    const int got[7] = { AT(4, 4), AT(16, 16), AT(40, 16), AT(64, 16), AT(112, 16), px[(16u * W + 112u) * 4u + 3u], peak };
#if UI_BLEND_SRGB
    const int want[7] = { 28, 46, 17, 114, 128, 128, 114 };
#else
    const int want[7] = { 28, 85, 20, 148, 188, 128, 148 };
#endif
    int bad = 0;
    for (int i = 0; i < 7; i++) {
        if (abs(got[i] - want[i]) > 1) { fprintf(stderr, "sample %d: %d, not %d\n", i, got[i], want[i]); bad = 3; }
    }
    blood_ui_close(host);
    free(px);
    return bad;
}
