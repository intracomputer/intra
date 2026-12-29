// A frame made of the lists on screen is not painted again (UI_PRESENT_IF_NEW), and one that differs in anything is: a
// box, a letter, the size, or a texture under the same lists. Run by mac_smoke_tests.blood.
#include "shell_mac.m"
enum { W = 64, H = 32 };
static uint32_t painted(uint64_t host) {
    BORROW_SHELL(s, host);
    return s ? s->metal_n : 0u;
}
static uint32_t draw(uint64_t host, const QuadInst *q, const char *text, uint64_t flags) {
    TextRun t; memset(&t, 0, sizeof(t));
    t.rect = (blood_f32x4){ 4, 4, 50, 20 }; t.byte_len = (uint32_t)strlen(text); t.size_milli = 14u * 16u;
    t.rgba[0] = t.rgba[1] = t.rgba[2] = t.rgba[3] = 255u;
    const uint32_t before = painted(host);
    if (!blood_ui_present_frame(host, q, 1, NULL, 0, NULL, 0, &t, 1, (const uint8_t *)text, strlen(text), NULL, 0, NULL, 0, NULL, 0, flags | 6u, 0)) return 9u;
    return painted(host) - before;
}
int main(void) {
    uint64_t host = blood_ui_open(W, H, (const uint8_t *)"same", 4, UI_WINDOW_HEADLESS_DAEMON | UI_WINDOW_SCALE_1X);
    if (!host) return 1;
    QuadInst q; memset(&q, 0, sizeof(q));
    q.rect = (blood_f32x4){ 0, 0, 40, 20 }; q.fill = (blood_f16x4){ 1, 0, 0, 1 };
    const uint64_t new = UI_PRESENT_IF_NEW;
    if (draw(host, &q, "one", new) != 1u) return 2;
    if (draw(host, &q, "one", new) != 0u || draw(host, &q, "one", new) != 0u) return 3;
    if (draw(host, &q, "one", 0) != 1u) return 4;
    if (draw(host, &q, "two", new) != 1u || draw(host, &q, "two", new) != 0u) return 5;
    q.rect[0] = 1.0f;
    if (draw(host, &q, "two", new) != 1u || draw(host, &q, "two", new) != 0u) return 6;
    // Offscreen is another picture than the one on screen, and leaves that one as it was.
    if (draw(host, &q, "three", UI_PRESENT_OFFSCREEN | new) != 1u || draw(host, &q, "two", new) != 0u) return 7;
    const uint8_t px[4] = { 255, 0, 0, 255 };
    if (!blood_ui_image(host, 0, px, sizeof(px), 1, 1) || draw(host, &q, "two", new) != 1u) return 8;
    blood_ui_set_logical_size(host, W * 2, H);
    if (draw(host, &q, "two", new) != 1u || draw(host, &q, "two", new) != 0u) return 10;
    blood_ui_close(host);
    return 0;
}
