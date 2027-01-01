// Which part of a shaped text is an emoji, and what it is made of: the same for measuring (wgpu_linux.c) and for drawing
// (text_linux.c), or words after one would lie over it. HarfBuzz keeps what is one sign to a reader in one cluster: a
// family, a flag, a hand of some colour.
#pragma once
#include "ui_linux.h"
#include "../ui_ime.h"
#include <ft2build.h>
#include FT_FREETYPE_H
#include <hb.h>

#define UI_EMOJI_FAMILY "Noto Color Emoji"
// The most glyphs one emoji is drawn with; one of more is drawn as the text's face has it.
#define UI_EMOJI_PARTS 8u

// How large an emoji is drawn to what its font holds: a font of bitmaps has one size.
static inline float ui_emoji_zoom(FT_Face ft, float px) {
    return ft->num_fixed_sizes > 0 && !FT_IS_SCALABLE(ft) && ft->size->metrics.y_ppem > 0 ? px / (float)ft->size->metrics.y_ppem : 1.0f;
}

// Glyph `i` begins a cluster that is an emoji: one that asks for colours (U+FE0F), half a flag, or one the text's face lacks
// and `words` (the face for what it lacks) does not write either. The glyph after that cluster, and its bytes [*from, *to). Else `i`.
static inline uint32_t ui_emoji_cluster(const hb_glyph_info_t *info, uint32_t count, uint32_t i, const uint8_t *s, uint32_t len,
                                        FT_Face words, uint32_t *from, uint32_t *to) {
    uint32_t at = info[i].cluster, end = i;
    if (i > 0u && info[i - 1u].cluster == at) return i;
    bool lacks = false;
    for (; end < count && info[end].cluster == at; end++) lacks = lacks || info[end].codepoint == 0u;
    *from = at;
    *to = end < count && info[end].cluster > at ? info[end].cluster : i > 0u && info[i - 1u].cluster > at ? info[i - 1u].cluster : len;
    // Most text is ASCII, and none of that alone is one.
    if (*to - *from < 2u) return i;
    bool asks = false;
    for (uint32_t k = *from; k + 2u < *to; k++) asks = asks || (s[k] == 0xEFu && s[k + 1u] == 0xB8u && s[k + 2u] == 0x8Fu);
    uint32_t sign = ui_utf8_scalar_at(s, len, at);
    if (asks || (sign >= 0x1F1E6u && sign <= 0x1F1FFu)) return end;
    return lacks && (sign >= 0x1F000u || !words || FT_Get_Char_Index(words, sign) == 0u) ? end : i;
}

// The glyphs of one emoji and how far each goes at `px` pixels; 0 when the font has not all of it.
static inline uint32_t ui_emoji_shape(hb_font_t *hb, FT_Face ft, hb_buffer_t *buf, const uint8_t *s, uint32_t len, float px,
                                      uint32_t gids[UI_EMOJI_PARTS], float adv[UI_EMOJI_PARTS]) {
    hb_buffer_clear_contents(buf);
    hb_buffer_add_utf8(buf, (const char *)s, (int)len, 0, (int)len);
    hb_buffer_guess_segment_properties(buf);
    hb_shape(hb, buf, NULL, 0);
    unsigned int count = 0;
    const hb_glyph_info_t *info = hb_buffer_get_glyph_infos(buf, &count);
    const hb_glyph_position_t *pos = hb_buffer_get_glyph_positions(buf, &count);
    uint32_t n = 0u;
    for (unsigned int i = 0; i < count; i++) {
        // What only joins the others, or asks for colours, is no glyph of its own.
        if (info[i].codepoint != 0u && pos[i].x_advance == 0) continue;
        if (info[i].codepoint == 0u || n == UI_EMOJI_PARTS) return 0u;
        if (FT_Load_Glyph(ft, info[i].codepoint, FT_LOAD_COLOR) != 0) return 0u;
        gids[n] = info[i].codepoint;
        adv[n++] = (float)ft->glyph->advance.x / 64.0f * ui_emoji_zoom(ft, px);
    }
    return n;
}
