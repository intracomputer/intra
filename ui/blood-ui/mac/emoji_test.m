// Emoji in a text, read back from real Metal: in their own colours whatever the ink, joined ones as one sign, as faded as
// the words, cut and melted with them, moved by parts of a pixel, and still right when the atlas they share with the icons
// grows. Run by mac_smoke_tests.blood.
#import <Foundation/Foundation.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "ui_clips.h"
#include "mac/ui_abi.h"
enum { W = 400, H = 100, S = 2, PW = W * S, PH = H * S };
static const size_t BYTES = (size_t)PW * PH * 4u;
static uint64_t host;
static float scale = S;

static TextRun run(uint32_t off, uint32_t len, float x, float y, float w, float h, float pt) {
    TextRun t; memset(&t, 0, sizeof(t));
    t.rect = (blood_f32x4){ x, y, w, h }; t.byte_off = off; t.byte_len = len; t.size_milli = (uint16_t)(pt * 16.0f);
    t.rgba[0] = t.rgba[1] = t.rgba[2] = 200u; t.rgba[3] = 255u;
    return t;
}
static void present(const TextRun *runs, uint32_t n, const IconRun *icons, uint32_t icon_n, const char *text, uint8_t *px) {
    blood_ui_present_frame(host, NULL, 0, NULL, 0, icons, icon_n, runs, n, (const uint8_t *)text, strlen(text), NULL, 0, NULL, 0, NULL, 0, UI_PRESENT_OFFSCREEN, 0);
    if (blood_ui_read_pixels(host, px, BYTES) == 0u) { fprintf(stderr, "no pixels\n"); exit(2); }
}

// What is drawn in a picture (BGRA): its box, how much has a colour, and how strong that is together.
typedef struct { int x0, y0, x1, y1, inked, coloured; double b, g, r, all, at_x; } Seen;
static Seen look(const uint8_t *px, int from, int to) {
    int w = (int)(W * scale), h = (int)(H * scale);
    Seen s = { .x0 = w, .y0 = h, .x1 = -1, .y1 = -1 };
    for (int y = 0; y < h; y++) for (int x = from; x < to && x < w; x++) {
        const uint8_t *c = px + (y * w + x) * 4;
        int hi = c[0] > c[1] ? c[0] : c[1], lo = c[0] < c[1] ? c[0] : c[1];
        if (c[2] > hi) hi = c[2];
        if (c[2] < lo) lo = c[2];
        s.all += hi; s.at_x += (double)hi * x; s.b += c[0]; s.g += c[1]; s.r += c[2];
        if (hi > 40) {
            s.inked++;
            if (x < s.x0) s.x0 = x;
            if (y < s.y0) s.y0 = y;
            if (x > s.x1) s.x1 = x;
            if (y > s.y1) s.y1 = y;
        }
        if (hi - lo > 40) s.coloured++;
    }
    return s;
}
static uint8_t *px;
static Seen word(const char *text, float pt) {
    TextRun t = run(0, (uint32_t)strlen(text), 10, 10, 380, 24, pt);
    present(&t, 1, NULL, 0, text, px);
    return look(px, 0, PW);
}
static Seen shown(TextRun t, const char *text) { present(&t, 1, NULL, 0, text, px); return look(px, 0, PW); }

static int bad;
static void want(int ok, const char *what) { if (!ok) { fprintf(stderr, "emoji: %s\n", what); bad = 3; } }

static void every(void) {
    Seen one = word("😀", 16);
    int wide = one.x1 - one.x0;
    want(one.coloured > one.inked / 2 && one.r > one.b * 1.5, "a smiley is yellow in grey words");
    want(word("Plain words, no colour", 16).coloured == 0, "words keep their ink");
    const char *joined[] = { "👨‍👩‍👧‍👦", "👩‍💻", "🏳️‍🌈", "🇧🇷", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "👍🏽", "1️⃣", "#️⃣" };
    for (int i = 0; i < 8; i++) {
        Seen s = word(joined[i], 16);
        want(s.coloured > 40 && s.x1 - s.x0 < wide * 5 / 4, joined[i]);
    }
    Seen pale = word("👋🏻", 16), dark = word("👋🏿", 16), flag = word("🇧🇷", 16);
    want(pale.all > dark.all * 1.4, "skin tones differ");
    want(flag.g > flag.r && flag.g > flag.b, "Brazil's flag is green");
    want(word("☀", 16).coloured == 0 && word("☀️", 16).coloured > 40, "a sign has a colour only with its selector");
    want(word("✔", 16).coloured == 0 && word("✔", 16).all > 1.2 * word("✔️", 16).all, "a plain check has the words' ink");
    Seen mid = word("mid🔥word", 16);
    want(mid.coloured > 100 && look(px, 0, mid.x0 + (int)(18 * scale)).coloured == 0 && look(px, mid.x1 - (int)(20 * scale), PW).coloured == 0, "an emoji in a word leaves its letters");
    // As tall at every size, also where it is larger than its place in the atlas.
    Seen small = word("🔥", 20);
    TextRun t = run(0, 4, 100, 5, 200, 90, 80);
    Seen large = shown(t, "🔥");
    want(fabs((double)(large.y1 - large.y0) / (small.y1 - small.y0) - 4.0) < 0.35, "a large emoji is its size");

    // Cut: whole emoji, then the sign that says so, in the words' ink.
    const char *row = "🎉🎉🎉🎉🎉🎉🎉🎉🎉🎉";
    t = run(0, (uint32_t)strlen(row), 10, 10, 100, 24, 16);
    Seen cut = shown(t, row);
    want(cut.x1 <= 110 * scale && cut.coloured > 200 && look(px, cut.x1 - (int)(8 * scale), PW).coloured == 0 && look(px, cut.x1 - (int)(8 * scale), PW).inked > 0, "a cut row ends in the words' own dots");

    // As faded as the words.
    Seen full = word("🔥", 16);
    t = run(0, 4, 10, 10, 380, 24, 16); t.rgba[3] = 128u;
    want(fabs(shown(t, "🔥").all / full.all - 0.5) < 0.04, "half the ink is half the emoji");
    t.rgba[3] = 255u; t.faint = 0.5f;
    want(fabs(shown(t, "🔥").all / full.all - 0.5) < 0.04, "a faded box fades it");
    t.faint = 0.0f; t.melt_at = 1.0f;
    want(shown(t, "🔥").all < full.all * 0.02, "it melts away with the words");
    t.melt_at = 0.0f; t.lit[0] = t.lit[1] = t.lit[2] = t.lit[3] = 255u; t.sheen_at = 8.0f;
    want(fabs(shown(t, "🔥").all - full.all) < 1.0, "a light on the words leaves it");

    // Moved by a quarter of a pixel at a time.
    t = run(0, 4, 10, 10, 380, 24, 16);
    double from = full.at_x / full.all;
    for (int i = 1; i < 5; i++) {
        t.shift = (blood_f32x2){ 0.25f * (float)i / scale, 0.0f };
        Seen s = shown(t, "🔥");
        want(fabs(s.at_x / s.all - from - 0.25 * i) < 0.03, "it moves by parts of a pixel");
    }
    t.shift = (blood_f32x2){ 0, 0 }; t.bend = (blood_f32x4){ -0.5f, 0, 0, -0.5f };
    Seen half = shown(t, "🔥");
    want(fabs((double)(half.y1 - half.y0) / (full.y1 - full.y0) - 0.5) < 0.12, "scaled with its words");
}

// More emoji than the atlas begins with room for: the first ones and an icon beside them stay as they were.
static void grown(uint8_t *before) {
    char text[2048]; uint32_t len = 0; TextRun runs[60];
    memcpy(text, "🔥", 5); len = 4;
    runs[0] = run(0, 4, 10, 10, 60, 60, 44);
    IconRun icon; memset(&icon, 0, sizeof(icon));
    icon.rect = (blood_f32x4){ 80, 10, 40, 40 }; icon.byte_off = 0; icon.byte_len = 4; icon.kind = UI_ICON_EMOJI; icon.rgba[3] = 255u;
    present(runs, 1, &icon, 1, text, before);
    for (int round = 0; round < 5; round++) {
        len = 4;
        for (uint32_t i = 1; i < 31; i++) {
            uint32_t c = 0x1F400u + (uint32_t)round * 30u + i;
            uint8_t u[4] = { 0xF0u, (uint8_t)(0x80u | (c >> 12 & 63u)), (uint8_t)(0x80u | (c >> 6 & 63u)), (uint8_t)(0x80u | (c & 63u)) };
            memcpy(text + len, u, 4);
            runs[i] = run(len, 4, 140 + (float)(i % 6) * 40, 10, 60, 60, 44);
            len += 4;
        }
        text[len] = 0;
        present(runs, 31, &icon, 1, text, px);
        int off = 0;
        for (int y = 0; y < H * scale; y++) for (int x = 0; x < 125 * scale; x++) for (int k = 0; k < 3; k++) {
            size_t at = ((size_t)y * (size_t)(W * scale) + (size_t)x) * 4u + (size_t)k;
            if (abs(px[at] - before[at]) > 2) off++;
        }
        want(off == 0, "what the atlas held is as it was once it has grown");
        want(look(px, (int)(140 * scale), PW).coloured > 2000, "the new ones are there");
    }
}

int main(void) {
    px = calloc(BYTES, 1u);
    uint8_t *before = calloc(BYTES, 1u);
    int side[2];
    for (int one = 0; one < 2; one++) {
        scale = one ? 1.0f : 2.0f;
        host = blood_ui_open(W, H, (const uint8_t *)"emoji", 5, UI_WINDOW_HEADLESS_DAEMON | (one ? UI_WINDOW_SCALE_1X : 0u));
        if (!host) return 1;
        every();
        Seen s = word("🔥", 20);
        side[one] = s.y1 - s.y0;
        grown(before);
        blood_ui_close(host);
    }
    want(abs(side[0] - 2 * side[1]) <= 2, "twice the pixels on a sharp screen");
    free(px); free(before);
    return bad;
}
