// Words turned and scaled (`TextRun.bend`), read back from real Metal: a quarter turn is the resting picture turned, pixel
// for pixel, half the size has half the reach, and a hair of a bend is the resting picture. Run by mac_smoke_tests.blood.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
enum { N = 80 };
static int draw(uint64_t host, uint8_t *px, blood_f32x4 bend, float dx, float dy) {
    const char *text = "FR7";
    TextRun t; memset(&t, 0, sizeof(t));
    t.rect = (blood_f32x4){ 10, 20, 60, 24 }; t.byte_len = 3u; t.size_milli = 16u * 16u;
    t.rgba[0] = t.rgba[1] = t.rgba[2] = 255u; t.rgba[3] = 255u;
    t.bend = bend; t.shift = (blood_f32x2){ dx, dy };
    blood_ui_present_frame(host, NULL, 0, NULL, 0, NULL, 0, &t, 1, (const uint8_t *)text, 3, NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    return blood_ui_read_pixels(host, px, (uint64_t)N * N * 4u) != (uint64_t)N * N * 4u;
}
// How far the ink goes across and down.
static void reach(const uint8_t *px, int out[2]) {
    int x0 = N, y0 = N, x1 = -1, y1 = -1;
    for (int y = 0; y < N; y++) for (int x = 0; x < N; x++) if (px[(y * N + x) * 4] > 60) {
        if (x < x0) x0 = x;
        if (y < y0) y0 = y;
        if (x > x1) x1 = x;
        if (y > y1) y1 = y;
    }
    out[0] = x1 - x0 + 1; out[1] = y1 - y0 + 1;
}
int main(void) {
    uint64_t host = blood_ui_open(N, N, (const uint8_t *)"bend", 4, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    if (!host) return 1;
    size_t bytes = (size_t)N * N * 4u;
    uint8_t *rest = calloc(bytes, 1u), *turned = calloc(bytes, 1u), *half = calloc(bytes, 1u), *hair = calloc(bytes, 1u);
    // A quarter turn about the run's top left, which then goes where the turned box fits: x' = 60 - y, y' = x.
    if (draw(host, rest, (blood_f32x4){ 0, 0, 0, 0 }, 0, 0) || draw(host, turned, (blood_f32x4){ -1, -1, 1, -1 }, 50 - 10, 10 - 20)) return 2;
    if (draw(host, half, (blood_f32x4){ -0.5f, 0, 0, -0.5f }, 0, 0) || draw(host, hair, (blood_f32x4){ -0.00001f, 0, 0, 0 }, 0, 0)) return 2;
    blood_ui_close(host);
    int worst_turn = 0, worst_hair = 0, ink = 0;
    for (int y = 20; y < 44; y++) for (int x = 10; x < 70; x++) {
        int a = rest[(y * N + x) * 4], hx = 50 - 1 - (y - 20), hy = 10 + (x - 10);
        ink += a > 60;
        int d = abs(a - turned[(hy * N + hx) * 4]), e = abs(a - hair[(y * N + x) * 4]);
        if (d > worst_turn) worst_turn = d;
        if (e > worst_hair) worst_hair = e;
    }
    int whole[2], small[2];
    reach(rest, whole);
    reach(half, small);
    free(rest); free(turned); free(half); free(hair);
    if (ink < 40 || worst_turn > 3 || worst_hair > 1 || abs(small[0] * 2 - whole[0]) > 3 || abs(small[1] * 2 - whole[1]) > 3) {
        fprintf(stderr, "ink %d, turned off by %d, a hair off by %d, whole %d x %d, half %d x %d\n", ink, worst_turn, worst_hair, whole[0], whole[1], small[0], small[1]);
        return 3;
    }
    return 0;
}
