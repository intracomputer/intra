// The light that runs along a text (`TextRun.sheen_at`, `lit`) and the end that melts (`TextRun.melt_at`), read back from
// real Metal: the letters under the light are brighter, those past the melt are gone, all others are as they were. Run by mac_smoke_tests.blood.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
enum { W = 160, H = 40 };
// The brightest ink of the left and of the right half.
static int draw(uint64_t host, uint8_t *px, float at, float tail, uint8_t lit, float melt, int out[2]) {
    const char *text = "HHHHHHHHHHHH";
    TextRun t; memset(&t, 0, sizeof(t));
    t.rect = (blood_f32x4){ 4, 8, 152, 24 }; t.byte_len = 12u; t.size_milli = 13u * 16u;
    t.rgba[0] = t.rgba[1] = t.rgba[2] = 100u; t.rgba[3] = 255u;
    t.sheen_at = at; t.sheen_tail = tail; t.lit[0] = t.lit[1] = t.lit[2] = 240u; t.lit[3] = lit; t.melt_at = melt;
    blood_ui_present_frame(host, NULL, 0, NULL, 0, NULL, 0, &t, 1, (const uint8_t *)text, 12, NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    if (blood_ui_read_pixels(host, px, (uint64_t)W * H * 4u) != (uint64_t)W * H * 4u) return 2;
    out[0] = out[1] = 0;
    for (int y = 0; y < H; y++) for (int x = 0; x < W; x++) {
        int c = px[(y * W + x) * 4], half = x < 60 ? 0 : 1;
        if (c > out[half]) out[half] = c;
    }
    return 0;
}
int main(void) {
    uint64_t host = blood_ui_open(W, H, (const uint8_t *)"sheen", 5, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    if (!host) return 1;
    uint8_t *px = calloc((size_t)W * H * 4u, 1u);
    int off[2], left[2], right[2], far[2], near[2], trail[2];
    if (draw(host, px, 20.0f, 0.0f, 0u, 0.0f, off) || draw(host, px, 20.0f, 0.0f, 255u, 0.0f, left) || draw(host, px, 90.0f, 0.0f, 255u, 0.0f, right)) return 2;
    // With a tail the light still reaches the letters it has passed, far behind its middle.
    if (draw(host, px, 90.0f, 200.0f, 255u, 0.0f, trail)) return 2;
    if (draw(host, px, 20.0f, 0.0f, 0u, 104.0f, far) || draw(host, px, 20.0f, 0.0f, 0u, 58.0f, near)) return 2;
    blood_ui_close(host);
    free(px);
    if (off[0] < 60 || left[0] < off[0] + 50 || abs(left[1] - off[1]) > 1 || right[1] < off[1] + 50 || abs(right[0] - off[0]) > 1) {
        fprintf(stderr, "off %d %d, left %d %d, right %d %d\n", off[0], off[1], left[0], left[1], right[0], right[1]);
        return 3;
    }
    if (trail[0] < off[0] + 25 || trail[1] < off[1] + 50) {
        fprintf(stderr, "trail %d %d, off %d %d\n", trail[0], trail[1], off[0], off[1]);
        return 5;
    }
    // Gone from 108 on, the letters before 60 are whole; gone from 62 on, there is only the ground after them.
    if (abs(far[0] - off[0]) > 1 || near[0] < 60 || near[1] > 8) {
        fprintf(stderr, "far %d %d, near %d %d, off %d %d\n", far[0], far[1], near[0], near[1], off[0], off[1]);
        return 4;
    }
    return 0;
}
