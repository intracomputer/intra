// A shader of an app's own (blood_ui_shader), read back from real Metal: its colour, values and time, the clip and the
// opacity around it, and nothing at all while its slot has none. Run by mac_smoke_tests.blood.
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
#include "ui_host_abi.h"
enum { W = 40, H = 20 };
static const char SRC[] = "static float4 shade(float2 at, float2 size, float scale, float time, thread const float4 *v) {\n"
    "    return float4(v[0].r, time, at.x < size.x * 0.5f ? 1.0f : 0.0f, v[3].a);\n}\n";
static uint8_t px[W * H * 4];
static int draw(uint64_t host, QuadInst q) {
    blood_ui_present_frame(host, &q, 1, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    return blood_ui_read_pixels(host, px, sizeof(px)) == sizeof(px);
}
static int is(int x, int r, int g, int b, int a) {
    const uint8_t *p = &px[(10 * W + x) * 4];
    int ok = abs(p[2] - r) < 3 && abs(p[1] - g) < 3 && abs(p[0] - b) < 3 && abs(p[3] - a) < 3;
    if (!ok) fprintf(stderr, "at %d: %d %d %d %d, not %d %d %d %d\n", x, p[2], p[1], p[0], p[3], r, g, b, a);
    return ok;
}
int main(void) {
    uint64_t host = blood_ui_open(W, H, (const uint8_t *)"shade", 5, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    if (!host) return 1;
    QuadInst q; memset(&q, 0, sizeof(q));
    q.rect = (blood_f32x4){ 0, 0, 40, 20 }; q.clip = (blood_f32x4){ 0, 0, 30, 20 };
    q.kind = UI_QUAD_MATERIAL_BASE + 3u;
    q.radii = (blood_f16x4){ 0.2f, 0, 0, 0 }; q.fill = (blood_f16x4){ 1, 1, 1, 1 }; q.second_ink = (blood_f16x4){ 0, 0, 0, 1 };
    // Fifteen steps of thirty a second: half a second.
    q.shadow = (blood_f16x4){ 0, 15, 30, 1 };
    if (blood_ui_shader(host, 9u, (const uint8_t *)SRC, sizeof(SRC) - 1, 0) || !blood_ui_shader(host, 3u, (const uint8_t *)SRC, sizeof(SRC) - 1, 0)) return 3;
    if (!draw(host, q) || !is(10, 51, 128, 255, 255) || !is(25, 51, 128, 0, 255) || !is(35, 0, 0, 0, 0)) return 4;
    q.kind--;
    if (!draw(host, q) || !is(10, 0, 0, 0, 0)) return 2;
    q.kind++;
    // Half as opaque: this target blends linear light.
    q.shadow = (blood_f16x4){ 0, 15, 30, 0.5f };
    if (!draw(host, q) || !is(10, 35, 92, 188, 128)) return 5;
    // A broken one leaves the slot as it was.
    (void)blood_ui_shader(host, 3u, (const uint8_t *)"broken", 6, 0);
    if (!draw(host, q) || !is(10, 35, 92, 188, 128)) return 6;
    blood_ui_close(host);
    return 0;
}
