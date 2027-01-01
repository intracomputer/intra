#pragma once
#include <stdint.h>

// Draws for a program that owns the window, the events and the screen, as blood_mac_embed does in a view of Chromium's: no
// window, no connection to the display, no pump of ours. The owner hands events in with blood_ui_post_event, lets the app
// take a step, and reads the frame with blood_ui_read_pixels: BGRA, premultiplied, encoded sRGB, clear where nothing of ours
// is. `scale_milli` is pixels for a point, in thousandths. Linux and Windows.
uint64_t blood_ui_embed(uint64_t w_pt, uint64_t h_pt, uint64_t scale_milli);
uint64_t blood_ui_embed_resize(uint64_t host, uint64_t w_pt, uint64_t h_pt, uint64_t scale_milli);
uint64_t blood_ui_embed_cursor(uint64_t host);
uint64_t blood_ui_embed_frames(uint64_t host);
uint64_t blood_ui_embed_copied(uint64_t host, uint8_t *out, uint64_t cap);

static inline float ui_embed_scale(uint64_t scale_milli) {
    uint64_t m = scale_milli < 500u ? 500u : scale_milli > 8000u ? 8000u : scale_milli;
    return (float)m / 1000.0f;
}

static inline uint32_t ui_embed_points(uint64_t n) { return n < 1u ? 1u : n > 16384u ? 16384u : (uint32_t)n; }
