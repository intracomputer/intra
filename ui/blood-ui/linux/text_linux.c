// HarfBuzz + FreeType + Fontconfig text for ui on Linux (pkg/ui/linux/text_linux.c): TextRuns
// shaped into 40-byte GlyphInst against one R8 2048x2048 atlas in 4 subpixel bins, the same
// instances, clip rects and layout rules metal_mac.m makes with CoreText (single lines centred on
// their rect with an ellipsis when they overflow it, and runs taller than 2.2 lines wrapped at
// 1.0 times the face's line height with no paragraph spacing).
#define _POSIX_C_SOURCE 200809L
#include "ui_linux.h"
#include "../ui_ime.h"
#include "../ui_clips.h"
#if UI_LINUX_HAS_TEXT
UI_LINUX_DEP_LIB("harfbuzz");
UI_LINUX_DEP_LIB("fontconfig");
UI_LINUX_DEP_LIB("freetype");
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <fontconfig/fontconfig.h>
#include <ft2build.h>
#include FT_FREETYPE_H
#include FT_TRUETYPE_TABLES_H
#include FT_MULTIPLE_MASTERS_H
#include <hb.h>
#include <hb-ft.h>
#include "emoji_linux.h"

#define FONT_CACHE   96u
// The glyph map is open-addressed; GLYPH_BITS sizes it, a power of two.
#define GLYPH_BITS   14u
#define GLYPH_CAP    (1u << GLYPH_BITS)
#define SHAPE_CAP    4096u
#define MAX_LINES    64u
#define PATH_CAP     1024u
#define GLYPH_MAX_PX 256u
// The fallback face takes the slot after the last registrable one.
#define FALLBACK_SLOT UI_FACE_SLOTS
// And the face of the emoji the one after that.
#define EMOJI_SLOT (UI_FACE_SLOTS + 1u)

// Where a face slot's glyphs come from: a font file and the face inside it.
typedef struct {
    char path[PATH_CAP];
    int  index;
    bool set;
} FaceFile;

// One face at one pixel size. key is (slot << 16) | (pixel size in quarter pixels).
typedef struct {
    uint32_t   key;
    FT_Face    ft;
    hb_font_t *hb;
    float      ascent_px;
    float      descent_px;
    float      line_px;
    float      cap_px;
    // How much smaller than its own bitmaps an emoji is drawn.
    float      zoom;
    uint64_t   last_use;
    bool       used;
} SizedFont;

typedef struct {
    uint64_t key;
    uint16_t x, y, w, h;
    int16_t  bx, by;
    // How much larger than its bitmap an emoji is drawn: over 1 past the size of the font's own bitmaps.
    float    grow;
    bool     used;
} GlyphEntry;

// One shaped glyph: its id in its face (the fallback face when fb), its advance and offsets in pixels.
typedef struct {
    uint32_t gid;
    uint32_t cluster;
    float    adv, dx, dy;
    bool     fb;
    bool     emoji;
} Shaped;

struct UiText {
    FT_Library   ft;
    float        scale;
    FaceFile     faces[UI_FACE_SLOTS];
    FaceFile     fallback;
    FaceFile     emoji;
    SizedFont    fonts[FONT_CACHE];
    uint64_t     clock;
    GlyphEntry   glyphs[GLYPH_CAP];
    uint8_t     *atlas;
    uint32_t     shelf_x, shelf_y, shelf_h;
    uint32_t     dirty_y0, dirty_y1;
    // Set when a glyph did not fit: the next frame starts the atlas over before it shapes.
    bool         atlas_full;
    hb_buffer_t *buf;
    // The emoji's own atlas, made for the first one.
    hb_buffer_t *emoji_buf;
    uint8_t     *emoji_atlas;
    uint32_t     emoji_x, emoji_y, emoji_h;
    bool         emoji_dirty;
    Shaped       shaped[SHAPE_CAP];
};

static float srgb_to_lin(uint8_t c) {
    float s = (float)c / 255.0f;
    return s <= 0.04045f ? s / 12.92f : powf((s + 0.055f) / 1.055f, 2.4f);
}

// The Fontconfig weight of system weight w (0 regular, 1 medium, 2 semibold, 3 bold).
static int fc_weight(uint32_t w) {
    return w == 0 ? FC_WEIGHT_REGULAR : (w == 1 ? FC_WEIGHT_MEDIUM : (w == 2 ? FC_WEIGHT_SEMIBOLD : FC_WEIGHT_BOLD));
}

int ui_text_weight_index(const char *path, uint32_t w) {
    FT_Library ft = NULL;
    FT_Face face = NULL;
    FT_MM_Var *var = NULL;
    int found = 0;
    if (FT_Init_FreeType(&ft) != 0) return 0;
    if (FT_New_Face(ft, path, 0, &face) == 0 && FT_Get_MM_Var(face, &var) == 0) {
        for (FT_UInt a = 0; a < var->num_axis; a++) {
            if (var->axis[a].tag != FT_MAKE_TAG('w', 'g', 'h', 't')) continue;
            FT_Fixed want = (FT_Fixed)(400u + 100u * w) << 16, off = 0;
            for (FT_UInt i = 0; i < var->num_namedstyles; i++) {
                FT_Fixed at = var->namedstyle[i].coords[a] - want;
                if (at < 0) at = -at;
                if (found == 0 || at < off) { found = (int)(i + 1u) << 16; off = at; }
            }
        }
        FT_Done_MM_Var(ft, var);
    }
    if (face) FT_Done_Face(face);
    FT_Done_FreeType(ft);
    return found;
}

static bool name_matches(FcPattern *m, const char *object, const char *want) {
    FcChar8 *got = NULL;
    for (int i = 0; FcPatternGetString(m, object, i, &got) == FcResultMatch; i++) {
        if (got && strcasecmp((const char *)got, want) == 0) return true;
    }
    return false;
}

// The file Fontconfig answers for 'name' (a family, or a PostScript name when 'object' is
// FC_POSTSCRIPT_NAME) at 'weight'. With 'exact', only a face whose own name is 'name' counts:
// Fontconfig always answers something, so a substitute would otherwise pass for the family asked.
static bool fc_find(const char *object, const char *name, int weight, bool exact, FaceFile *out) {
    FcPattern *pat = FcPatternCreate();
    if (!pat) return false;
    FcPatternAddString(pat, object, (const FcChar8 *)name);
    FcPatternAddInteger(pat, FC_WEIGHT, weight);
    FcConfigSubstitute(NULL, pat, FcMatchPattern);
    FcDefaultSubstitute(pat);
    FcResult res = FcResultNoMatch;
    FcPattern *m = FcFontMatch(NULL, pat, &res);
    bool ok = false;
    if (m) {
        FcChar8 *file = NULL;
        int index = 0;
        if (FcPatternGetString(m, FC_FILE, 0, &file) == FcResultMatch && file &&
            (!exact || name_matches(m, object, name))) {
            if (FcPatternGetInteger(m, FC_INDEX, 0, &index) != FcResultMatch) index = 0;
            snprintf(out->path, sizeof(out->path), "%s", (const char *)file);
            out->index = index;
            out->set = true;
            ok = true;
        }
        FcPatternDestroy(m);
    }
    FcPatternDestroy(pat);
    return ok;
}

static void forget_glyphs(UiText *t) {
    memset(t->glyphs, 0, sizeof(t->glyphs));
    memset(t->atlas, 0, (size_t)UI_ATLAS_DIM * UI_ATLAS_DIM);
    t->shelf_x = 1; t->shelf_y = 1; t->shelf_h = 0;
    t->dirty_y0 = 0; t->dirty_y1 = UI_ATLAS_DIM;
    t->atlas_full = false;
    t->emoji_x = 1; t->emoji_y = 1; t->emoji_h = 0;
    if (t->emoji_atlas) memset(t->emoji_atlas, 0, (size_t)UI_EMOJI_DIM * UI_EMOJI_DIM * 4u);
}

static void drop_font(SizedFont *f) {
    if (f->hb) hb_font_destroy(f->hb);
    if (f->ft) FT_Done_Face(f->ft);
    memset(f, 0, sizeof(*f));
}

UiText *ui_text_create(float scale) {
    UiText *t = calloc(1, sizeof(UiText));
    if (!t) return NULL;
    t->atlas = calloc((size_t)UI_ATLAS_DIM * UI_ATLAS_DIM, 1);
    t->buf = hb_buffer_create();
    t->emoji_buf = hb_buffer_create();
    if (!t->atlas || !hb_buffer_allocation_successful(t->buf) || FT_Init_FreeType(&t->ft) != 0 || !FcInit()) {
        ui_text_destroy(t);
        return NULL;
    }
    t->scale = (isfinite(scale) && scale >= 0.25f) ? scale : 1.0f;
    for (uint32_t w = 0; w < 4; w++) fc_find(FC_FAMILY, "sans-serif", fc_weight(w), false, &t->faces[w]);
    fc_find(FC_FAMILY, "monospace", FC_WEIGHT_REGULAR, false, &t->faces[UI_FACE_MONO]);
    fc_find(FC_FAMILY, "sans-serif", FC_WEIGHT_LIGHT, false, &t->faces[UI_FACE_LIGHT]);
    fc_find(FC_FAMILY, "monospace", FC_WEIGHT_REGULAR, false, &t->faces[UI_FACE_TABULAR_MONO]);
    if (!fc_find(FC_FAMILY, "DejaVu Sans", FC_WEIGHT_REGULAR, true, &t->fallback) &&
        !fc_find(FC_FAMILY, "Noto Sans", FC_WEIGHT_REGULAR, true, &t->fallback)) {
        t->fallback = t->faces[0];
    }
    fc_find(FC_FAMILY, UI_EMOJI_FAMILY, FC_WEIGHT_REGULAR, true, &t->emoji);
    if (!t->faces[0].set) {
        fprintf(stderr, "ui text: Fontconfig found no sans-serif face\n");
        ui_text_destroy(t);
        return NULL;
    }
    forget_glyphs(t);
    return t;
}

void ui_text_destroy(UiText *t) {
    if (!t) return;
    for (uint32_t i = 0; i < FONT_CACHE; i++) {
        if (t->fonts[i].used) drop_font(&t->fonts[i]);
    }
    if (t->buf) hb_buffer_destroy(t->buf);
    if (t->emoji_buf) hb_buffer_destroy(t->emoji_buf);
    free(t->emoji_atlas);
    if (t->ft) FT_Done_FreeType(t->ft);
    free(t->atlas);
    free(t);
}

void ui_text_set_scale(UiText *t, float scale) {
    if (!t || !isfinite(scale) || scale < 0.25f || scale == t->scale) return;
    // Faces are sized in pixels, and glyphs rasterized at the old scale would draw at the wrong size.
    t->scale = scale;
    for (uint32_t i = 0; i < FONT_CACHE; i++) {
        if (t->fonts[i].used) drop_font(&t->fonts[i]);
    }
    t->atlas_full = true;
}

void ui_text_begin_frame(UiText *t) {
    if (t && t->atlas_full) forget_glyphs(t);
}

bool ui_text_register_face(UiText *t, uint32_t face, const uint8_t *spec, uint64_t spec_len, uint32_t weight) {
    if (!t || face < UI_FACE_USER || face >= UI_FACE_SLOTS || !spec || spec_len == 0 || spec_len >= PATH_CAP) return false;
    if (memchr(spec, 0, (size_t)spec_len) != NULL) return false;
    char name[PATH_CAP];
    memcpy(name, spec, (size_t)spec_len);
    name[spec_len] = 0;
    FaceFile found = { .set = false };
    if (memchr(name, '/', (size_t)spec_len)) {
        // A spec with a slash is a font file; it counts only when FreeType opens a face in it.
        FT_Face probe = NULL;
        if (FT_New_Face(t->ft, name, 0, &probe) == 0) {
            FT_Done_Face(probe);
            snprintf(found.path, sizeof(found.path), "%s", name);
            found.index = ui_text_weight_index(name, weight > 3 ? 3 : weight);
            found.set = true;
        }
    } else {
        int w = fc_weight(weight > 3 ? 3 : weight);
        if (!fc_find(FC_FAMILY, name, w, true, &found)) fc_find(FC_POSTSCRIPT_NAME, name, w, true, &found);
    }
    // Whatever the slot held before, no glyph or sized face made from it is used again.
    for (uint32_t i = 0; i < FONT_CACHE; i++) {
        if (t->fonts[i].used && (t->fonts[i].key >> 16) == face) drop_font(&t->fonts[i]);
    }
    t->atlas_full = true;
    t->faces[face] = found;
    return found.set;
}

// Slot 'slot' at 'size_milli', made on first use and kept in a small LRU; a slot nobody filled
// is the regular sans.
static SizedFont *get_font(UiText *t, uint32_t slot, uint16_t size_milli) {
    // A zero size is the invalid/non-positive sentinel: draw nothing, never clamp up to 6 pt.
    if (!t || size_milli == 0u) return NULL;
    const FaceFile *ff;
    if (slot == FALLBACK_SLOT) {
        ff = &t->fallback;
    } else if (slot == EMOJI_SLOT) {
        if (!t->emoji.set) return NULL;
        ff = &t->emoji;
    } else {
        if (slot >= UI_FACE_SLOTS || !t->faces[slot].set) slot = 0;
        ff = &t->faces[slot];
    }
    float pt = (float)size_milli / 16.0f;
    if (pt < 6.0f) pt = 6.0f;
    float q4 = roundf(pt * t->scale * 4.0f);
    uint32_t px_q4 = q4 < 24.0f ? 24u : (q4 > 65535.0f ? 65535u : (uint32_t)q4);
    uint32_t key = (slot << 16) | px_q4;
    uint32_t free_ix = FONT_CACHE, cold = FONT_CACHE;
    for (uint32_t i = 0; i < FONT_CACHE; i++) {
        SizedFont *f = &t->fonts[i];
        if (f->used && f->key == key) {
            f->last_use = ++t->clock;
            return f;
        }
        if (!f->used) {
            if (free_ix == FONT_CACHE) free_ix = i;
        } else if (cold == FONT_CACHE || f->last_use < t->fonts[cold].last_use) {
            cold = i;
        }
    }
    // Evicting a sized face leaves the atlas alone: a raster stays keyed by slot, size and glyph,
    // and the face made again for that key is the same face.
    SizedFont *f = &t->fonts[free_ix < FONT_CACHE ? free_ix : cold];
    if (f->used) drop_font(f);
    FT_Face face = NULL;
    if (FT_New_Face(t->ft, ff->path, ff->index, &face) != 0) return NULL;
    if (FT_Set_Char_Size(face, 0, (FT_F26Dot6)(px_q4 * 16u), 72, 72) != 0 &&
        !(slot == EMOJI_SLOT && face->num_fixed_sizes > 0 && FT_Select_Size(face, 0) == 0)) {
        FT_Done_Face(face);
        return NULL;
    }
    hb_font_t *hb = hb_ft_font_create_referenced(face);
    if (!hb) {
        FT_Done_Face(face);
        return NULL;
    }
    f->key = key;
    f->ft = face;
    f->hb = hb;
    f->zoom = ui_emoji_zoom(face, (float)px_q4 * 0.25f);
    // As the font says them: `size->metrics` has them rounded to whole pixels, and Core Text does not round.
    float px_unit = face->units_per_EM > 0u ? (float)px_q4 * 0.25f / (float)face->units_per_EM : 0.0f;
    f->ascent_px = px_unit > 0.0f ? (float)face->ascender * px_unit : (float)face->size->metrics.ascender / 64.0f;
    f->descent_px = px_unit > 0.0f ? -(float)face->descender * px_unit : -(float)face->size->metrics.descender / 64.0f;
    f->line_px = fmaxf(px_unit > 0.0f ? (float)face->height * px_unit : (float)face->size->metrics.height / 64.0f, f->ascent_px + f->descent_px);
    float cap_px = 0.0f;
    const TT_OS2 *os2 = (const TT_OS2 *)FT_Get_Sfnt_Table(face, FT_SFNT_OS2);
    if (os2 && os2->version >= 2u && os2->version != 0xFFFFu && os2->sCapHeight > 0 && face->units_per_EM > 0u) {
        cap_px = (float)FT_MulFix(os2->sCapHeight, face->size->metrics.y_scale) / 64.0f;
    }
    if (!(cap_px > 0.0f)) {
        FT_UInt h_gid = FT_Get_Char_Index(face, 'H');
        if (h_gid != 0u && FT_Load_Glyph(face, h_gid, FT_LOAD_DEFAULT | FT_LOAD_TARGET_LIGHT) == 0) {
            if (face->glyph->metrics.horiBearingY > 0) {
                cap_px = (float)face->glyph->metrics.horiBearingY / 64.0f;
            } else if (face->glyph->metrics.height > 0) {
                cap_px = (float)face->glyph->metrics.height / 64.0f;
            }
        }
    }
    f->cap_px = cap_px > 0.0f ? cap_px : 0.0f;
    f->last_use = ++t->clock;
    f->used = true;
    return f;
}

static const GlyphEntry *raster(UiText *t, SizedFont *f, uint32_t gid, uint32_t subbin) {
    // slot and size 25 bits | glyph 24 | subpixel bin 2.
    uint64_t key = ((uint64_t)f->key << 26) | ((uint64_t)(gid & 0xFFFFFFu) << 2) | (uint64_t)(subbin & 3u);
    uint32_t home = (uint32_t)((key * 0x9E3779B97F4A7C15uLL) >> (64u - GLYPH_BITS));
    uint32_t ix = GLYPH_CAP;
    for (uint32_t probe = 0; probe < 64u; probe++) {
        uint32_t i = (home + probe) & (GLYPH_CAP - 1u);
        if (!t->glyphs[i].used) { ix = i; break; }
        if (t->glyphs[i].key == key) return &t->glyphs[i];
    }
    // 64 occupied probes is a saturated map, not a missing glyph: start over on the next frame.
    if (ix == GLYPH_CAP) { t->atlas_full = true; return NULL; }
    GlyphEntry *e = &t->glyphs[ix];

    FT_Vector delta = { (FT_Pos)(subbin * 16u), 0 };
    FT_Set_Transform(f->ft, NULL, &delta);
    FT_Error err = FT_Load_Glyph(f->ft, gid, FT_LOAD_DEFAULT | FT_LOAD_TARGET_LIGHT);
    if (!err) err = FT_Render_Glyph(f->ft->glyph, FT_RENDER_MODE_NORMAL);
    FT_Set_Transform(f->ft, NULL, NULL);
    const FT_Bitmap *bm = &f->ft->glyph->bitmap;
    uint32_t gw = err ? 0u : bm->width;
    uint32_t gh = err ? 0u : bm->rows;
    size_t stride = bm->pitch >= 0 ? (size_t)bm->pitch : (size_t)(-(ptrdiff_t)bm->pitch);
    if (gw == 0 || gh == 0 || gw > GLYPH_MAX_PX || gh > GLYPH_MAX_PX || !bm->buffer || stride < gw || bm->pixel_mode != FT_PIXEL_MODE_GRAY) {
        // Nothing to draw (a space, a colour bitmap): remember that, so it is not loaded again.
        *e = (GlyphEntry){ .key = key, .used = true };
        return e;
    }
    if (t->shelf_x + gw + 1u >= UI_ATLAS_DIM) {
        t->shelf_x = 1u;
        t->shelf_y += t->shelf_h + 1u;
        t->shelf_h = 0u;
    }
    if (t->shelf_y + gh + 1u >= UI_ATLAS_DIM) {
        // Never wipe mid-frame: glyphs this frame already placed name these texels.
        t->atlas_full = true;
        return NULL;
    }
    uint32_t ax = t->shelf_x, ay = t->shelf_y;
    for (uint32_t r = 0; r < gh; r++) {
        // A negative pitch is FreeType's bottom-up flow: the buffer holds the last row first, so
        // top row r sits (gh - 1 - r) rows of |pitch| bytes past the buffer, never before it.
        size_t row = (size_t)(bm->pitch >= 0 ? r : gh - 1u - r) * stride;
        memcpy(t->atlas + (size_t)(ay + r) * UI_ATLAS_DIM + ax, bm->buffer + row, gw);
    }
    t->shelf_x += gw + 1u;
    if (gh > t->shelf_h) t->shelf_h = gh;
    if (ay < t->dirty_y0) t->dirty_y0 = ay;
    if (ay + gh > t->dirty_y1) t->dirty_y1 = ay + gh;
    *e = (GlyphEntry){
        .key = key,
        .x = (uint16_t)ax, .y = (uint16_t)ay, .w = (uint16_t)gw, .h = (uint16_t)gh,
        .bx = (int16_t)f->ft->glyph->bitmap_left, .by = (int16_t)f->ft->glyph->bitmap_top,
        .used = true,
    };
    return e;
}

// An emoji in its atlas, its bitmap made as small as it is drawn: each texel is the mean of what it covers.
static const GlyphEntry *raster_emoji(UiText *t, SizedFont *f, uint32_t gid) {
    uint64_t key = ((uint64_t)f->key << 26) | ((uint64_t)(gid & 0xFFFFFFu) << 2);
    uint32_t home = (uint32_t)((key * 0x9E3779B97F4A7C15uLL) >> (64u - GLYPH_BITS));
    uint32_t ix = GLYPH_CAP;
    for (uint32_t probe = 0; probe < 64u; probe++) {
        uint32_t i = (home + probe) & (GLYPH_CAP - 1u);
        if (!t->glyphs[i].used) { ix = i; break; }
        if (t->glyphs[i].key == key) return &t->glyphs[i];
    }
    if (ix == GLYPH_CAP) { t->atlas_full = true; return NULL; }
    if (!t->emoji_atlas) t->emoji_atlas = calloc((size_t)UI_EMOJI_DIM * UI_EMOJI_DIM, 4u);
    if (!t->emoji_atlas) return NULL;
    GlyphEntry *e = &t->glyphs[ix];
    FT_GlyphSlot g = f->ft->glyph;
    if (FT_Load_Glyph(f->ft, gid, FT_LOAD_COLOR | FT_LOAD_RENDER) != 0 || g->bitmap.pixel_mode != FT_PIXEL_MODE_BGRA ||
        g->bitmap.width == 0u || g->bitmap.rows == 0u || g->bitmap.pitch <= 0) {
        *e = (GlyphEntry){ .key = key, .used = true };
        return e;
    }
    const FT_Bitmap *bm = &g->bitmap;
    float small = fminf(f->zoom, 1.0f);
    // The edges of the drawn box, on whole pixels round where the bitmap lies.
    int x0 = (int)floorf((float)g->bitmap_left * small), x1 = (int)ceilf((float)(g->bitmap_left + (int)bm->width) * small);
    int y0 = (int)ceilf((float)g->bitmap_top * small), y1 = (int)floorf((float)(g->bitmap_top - (int)bm->rows) * small);
    uint32_t w = (uint32_t)(x1 - x0), h = (uint32_t)(y0 - y1);
    if (w + 3u > UI_EMOJI_DIM || h + 3u > UI_EMOJI_DIM) { *e = (GlyphEntry){ .key = key, .used = true }; return e; }
    if (t->emoji_x + w + 2u >= UI_EMOJI_DIM) { t->emoji_x = 1u; t->emoji_y += t->emoji_h + 2u; t->emoji_h = 0u; }
    if (t->emoji_y + h + 2u >= UI_EMOJI_DIM) { t->atlas_full = true; return NULL; }
    for (uint32_t y = 0; y < h; y++) for (uint32_t x = 0; x < w; x++) {
        // This texel's box in the font's bitmap, and the share of each of its texels in it.
        float l = ((float)(x0 + (int)x)) / small - (float)g->bitmap_left, r = l + 1.0f / small;
        float o = (float)g->bitmap_top - (float)(y0 - (int)y) / small, u = o + 1.0f / small;
        float sum[4] = { 0.0f, 0.0f, 0.0f, 0.0f };
        for (int sy = (int)fmaxf(floorf(o), 0.0f); sy < (int)bm->rows && (float)sy < u; sy++) {
            float part_y = fminf(u, (float)(sy + 1)) - fmaxf(o, (float)sy);
            for (int sx = (int)fmaxf(floorf(l), 0.0f); sx < (int)bm->width && (float)sx < r; sx++) {
                float part = part_y * (fminf(r, (float)(sx + 1)) - fmaxf(l, (float)sx));
                const uint8_t *px = bm->buffer + (size_t)sy * (size_t)bm->pitch + (size_t)sx * 4u;
                for (int c = 0; c < 4; c++) sum[c] += part * (float)px[c];
            }
        }
        uint8_t *to = t->emoji_atlas + ((size_t)(t->emoji_y + y) * UI_EMOJI_DIM + t->emoji_x + x) * 4u;
        for (int c = 0; c < 4; c++) to[c] = (uint8_t)fminf(255.0f, roundf(sum[c] * small * small));
    }
    *e = (GlyphEntry){
        .key = key, .x = (uint16_t)t->emoji_x, .y = (uint16_t)t->emoji_y, .w = (uint16_t)w, .h = (uint16_t)h,
        .bx = (int16_t)x0, .by = (int16_t)y0, .grow = f->zoom / small, .used = true,
    };
    t->emoji_x += w + 2u;
    if (h > t->emoji_h) t->emoji_h = h;
    t->emoji_dirty = true;
    return e;
}

const uint8_t *ui_text_take_emoji(UiText *t) {
    if (!t || !t->emoji_dirty) return NULL;
    t->emoji_dirty = false;
    return t->emoji_atlas;
}

// Shapes 'len' bytes into t->shaped; a glyph 'f' lacks comes from the fallback face. Answers the
// glyph count and, through width_px, their whole advance.
static uint32_t shape(UiText *t, SizedFont *f, SizedFont *fb, uint16_t size_milli, const uint8_t *s, uint32_t len, float *width_px) {
    hb_buffer_clear_contents(t->buf);
    // HarfBuzz's UTF-8 entry points take int lengths; a run longer than int can hold is cut there.
    int hb_len = len > 0x7FFFFFFFu ? 0x7FFFFFFF : (int)len;
    hb_buffer_add_utf8(t->buf, (const char *)s, hb_len, 0, hb_len);
    hb_buffer_guess_segment_properties(t->buf);
    hb_shape(f->hb, t->buf, NULL, 0);
    unsigned int count = 0;
    const hb_glyph_info_t *info = hb_buffer_get_glyph_infos(t->buf, &count);
    const hb_glyph_position_t *pos = hb_buffer_get_glyph_positions(t->buf, &count);
    uint32_t n = 0;
    float w = 0.0f;
    for (uint32_t i = 0; i < count && n < SHAPE_CAP; i++) {
        uint32_t from, to;
        uint32_t past = ui_emoji_cluster(info, count, i, s, len, fb ? fb->ft : NULL, &from, &to);
        SizedFont *em = past > i ? get_font(t, EMOJI_SLOT, size_milli) : NULL;
        uint32_t gids[UI_EMOJI_PARTS];
        float adv[UI_EMOJI_PARTS];
        uint32_t parts = em ? ui_emoji_shape(em->hb, em->ft, t->emoji_buf, s + from, to - from, (float)(em->key & 0xFFFFu) * 0.25f, gids, adv) : 0u;
        for (uint32_t k = 0; k < parts && n < SHAPE_CAP; k++) {
            t->shaped[n++] = (Shaped){ .gid = gids[k], .cluster = from, .adv = adv[k], .emoji = true };
            w += adv[k];
        }
        if (parts > 0u) { i = past - 1u; continue; }
        Shaped g = {
            .gid = info[i].codepoint, .cluster = info[i].cluster,
            .adv = (float)pos[i].x_advance / 64.0f,
            .dx = (float)pos[i].x_offset / 64.0f, .dy = (float)pos[i].y_offset / 64.0f,
            .fb = false,
        };
        if (g.gid == 0 && fb) {
            FT_UInt fg = FT_Get_Char_Index(fb->ft, ui_utf8_scalar_at(s, len, g.cluster));
            if (fg && FT_Load_Glyph(fb->ft, fg, FT_LOAD_DEFAULT | FT_LOAD_TARGET_LIGHT) == 0) {
                g = (Shaped){ .gid = fg, .cluster = g.cluster, .adv = (float)fb->ft->glyph->advance.x / 64.0f, .fb = true };
            }
        }
        t->shaped[n++] = g;
        w += g.adv;
    }
    *width_px = w;
    return n;
}

typedef struct {
    blood_f16x4 color;
    uint32_t    clip_ix;
    GlyphInst  *out;
    uint32_t    n;
    uint32_t    cap;
    // The run's TextRun.shift in pixels and its TextRun.loose: zero for a run at rest.
    float       shift_x, shift_y, loose;
    // How opaque its emoji are: as its ink, less TextRun.faint.
    float       emoji_alpha;
    uint16_t    size_milli;
} Emit;

// Puts an emoji of a run on whole pixels (emit_color_glyph in metal_mac.m).
static void emit_emoji(UiText *t, Emit *em, uint32_t gid, float gx, float gy) {
    SizedFont *f = get_font(t, EMOJI_SLOT, em->size_milli);
    if (em->n >= em->cap || !f || !isfinite(gx) || !isfinite(gy) || !(em->emoji_alpha > 0.0f)) return;
    const GlyphEntry *e = raster_emoji(t, f, gid);
    if (!e || e->w == 0) return;
    float inv = 1.0f / (float)UI_EMOJI_DIM, x = roundf(gx), y = roundf(gy);
    em->out[em->n++] = (GlyphInst){
        .pos = { x + e->grow * (float)e->bx + em->shift_x + em->loose * (gx - x), y - e->grow * (float)e->by + em->shift_y + em->loose * (gy - y) },
        .color = { 0, 0, 0, (_Float16)-em->emoji_alpha },
        .size = { (_Float16)(e->grow * (float)e->w), (_Float16)(e->grow * (float)e->h) },
        .uv_pos = { (_Float16)((float)e->x * inv), (_Float16)((float)e->y * inv) },
        .uv_size = { (_Float16)((float)e->w * inv), (_Float16)((float)e->h * inv) },
        .clip_ix = em->clip_ix,
    };
}

static void emit_glyph(UiText *t, Emit *em, SizedFont *f, uint32_t gid, float gx, float base_px, float dy) {
    if (em->n >= em->cap || !isfinite(gx) || !isfinite(base_px) || !isfinite(dy)) return;
    float fl = floorf(gx);
    uint32_t subbin = (uint32_t)floorf((gx - fl) * 4.0f) & 3u;
    const GlyphEntry *e = raster(t, f, gid, subbin);
    if (!e || e->w == 0 || e->h == 0) return;
    float inv = 1.0f / (float)UI_ATLAS_DIM;
    GlyphInst *g = &em->out[em->n++];
    // At rest a glyph is the raster of its quarter-pixel bin on a whole pixel, and its baseline is
    // on a whole pixel. A run in motion is that same raster moved by its shift, between pixels
    // (glyph_fs), plus the share of the rest's rounding it has let go of.
    float snap_y = roundf(base_px - dy);
    g->pos = (blood_f32x2){ fl + (float)e->bx, snap_y - (float)e->by };
    if (em->shift_x != 0.0f || em->shift_y != 0.0f || em->loose != 0.0f) {
        g->pos = (blood_f32x2){
            g->pos[0] + em->shift_x + em->loose * (gx - fl - 0.25f * (float)subbin),
            g->pos[1] + em->shift_y + em->loose * (base_px - dy - snap_y),
        };
    }
    g->color = em->color;
    g->size = (blood_f16x2){ (_Float16)e->w, (_Float16)e->h };
    g->uv_pos = (blood_f16x2){ (_Float16)((float)e->x * inv), (_Float16)((float)e->y * inv) };
    g->uv_size = (blood_f16x2){ (_Float16)((float)e->w * inv), (_Float16)((float)e->h * inv) };
    g->clip_ix = em->clip_ix;
    g->bend = (blood_f16x4){ 0, 0, 0, 0 };
}

// Shaped glyphs [i0, i1) from pen x_px on the baseline base_px.
static void emit_range(UiText *t, Emit *em, SizedFont *f, SizedFont *fb, uint32_t i0, uint32_t i1, float x_px, float base_px) {
    float pen = x_px;
    for (uint32_t i = i0; i < i1; i++) {
        const Shaped *g = &t->shaped[i];
        if (g->emoji) emit_emoji(t, em, g->gid, pen, base_px);
        else emit_glyph(t, em, g->fb ? fb : f, g->gid, pen + g->dx, base_px, g->dy);
        pen += g->adv;
    }
}

// A field's line that scrolled in its own clip: it is drawn whole, and never cut short with an ellipsis.
static bool self_clipped(const TextRun *tr, float shift_x, blood_f32x4 clip) {
    return shift_x < 0.0f && clip[2] > 0.0f && clip[3] > 0.0f && clip[0] >= tr->rect[0] - 0.5f &&
           clip[0] + clip[2] <= tr->rect[0] + tr->rect[2] + 0.5f;
}

static void emit_line(UiText *t, Emit *em, SizedFont *f, SizedFont *fb, const uint8_t *s, uint32_t len, const TextRun *tr, bool scrolled) {
    float sc = t->scale;
    float box_x = tr->rect[0] * sc, box_w = tr->rect[2] * sc;
    float tw = 0.0f;
    uint32_t n = shape(t, f, fb, tr->size_milli, s, len, &tw);
    uint32_t keep = n;
    uint32_t ell = 0;
    if (!scrolled && tw > (tr->rect[2] + 1.0f) * sc && tr->rect[2] > 20.0f) {
        // Too wide: as many glyphs as fit beside an ellipsis, then the ellipsis.
        float ell_adv = 0.0f;
        ell = FT_Get_Char_Index(f->ft, 0x2026u);
        if (ell && FT_Load_Glyph(f->ft, ell, FT_LOAD_DEFAULT | FT_LOAD_TARGET_LIGHT) == 0) ell_adv = (float)f->ft->glyph->advance.x / 64.0f;
        float w = 0.0f;
        keep = 0;
        while (keep < n && w + t->shaped[keep].adv <= box_w - ell_adv) w += t->shaped[keep++].adv;
        tw = w + ell_adv;
    }
    float ox = box_x;
    uint8_t al = tr->align & 0x03u;
    if (al == 1 && tw < box_w) ox += (box_w - tw) * 0.5f;
    else if (al == 2 && tw < box_w) ox += box_w - tw;
    float base = ((tr->align & UI_RUN_TRIM_CAP) != 0u && f->cap_px > 0.0f)
        ? (tr->rect[1] * sc + (tr->rect[3] * sc + f->cap_px) * 0.5f)
        : (tr->rect[1] * sc + (tr->rect[3] * sc + f->ascent_px - f->descent_px) * 0.5f);
    emit_range(t, em, f, fb, 0, keep, ox, base);
    if (keep < n && ell) {
        float pen = ox;
        for (uint32_t i = 0; i < keep; i++) pen += t->shaped[i].adv;
        emit_glyph(t, em, f, ell, pen, base, 0.0f);
    }
}

// A run taller than 2.2 lines: each paragraph wrapped greedily at its spaces.
static void emit_wrapped(UiText *t, Emit *em, SizedFont *f, SizedFont *fb, const uint8_t *s, uint32_t len, const TextRun *tr) {
    float sc = t->scale;
    float box_x = tr->rect[0] * sc, box_w = tr->rect[2] * sc;
    float bottom = (tr->rect[1] + tr->rect[3]) * sc;
    // Lines of the app's own height (`Font.line_pt`), the ink in the middle of each.
    bool own_line = isfinite(tr->line_pt) && tr->line_pt > 0.0f && tr->line_pt < 4096.0f;
    float pitch = own_line ? tr->line_pt * sc : f->line_px;
    float base = tr->rect[1] * sc + (own_line ? (pitch + f->ascent_px - f->descent_px) * 0.5f : pitch - f->descent_px);
    // What is below the baseline of a line: its own part, whatever the ink takes.
    float below = own_line ? (pitch - f->ascent_px + f->descent_px) * 0.5f - sc : f->descent_px;
    uint8_t al = tr->align & 0x03u;
    uint32_t lines = 0;
    uint32_t p0 = 0;
    while (p0 <= len) {
        uint32_t p1 = p0;
        while (p1 < len && s[p1] != '\n') p1++;
        float pw = 0.0f;
        uint32_t n = p1 > p0 ? shape(t, f, fb, tr->size_milli, s + p0, p1 - p0, &pw) : 0;
        uint32_t start = 0;
        do {
            if (base + below > bottom + 0.5f || lines >= MAX_LINES) return;
            float w = 0.0f;
            uint32_t i = start, brk = UINT32_MAX;
            while (i < n) {
                float a = t->shaped[i].adv;
                // A space hangs over the edge: it never takes the word before it to the next line. Half a pixel is the rounding of
                // the box, which layout made just as wide as its widest line.
                bool space = s[p0 + t->shaped[i].cluster] == ' ';
                if (space) brk = i;
                if (w + a > box_w + 0.5f && i > start) {
                    if (space) i++;
                    break;
                }
                w += a;
                i++;
            }
            uint32_t end = i, next = i;
            if (brk != UINT32_MAX && brk > start && (i < n || brk == n - 1u)) { end = brk; next = brk + 1; }
            float lw = 0.0f;
            for (uint32_t k = start; k < end; k++) lw += t->shaped[k].adv;
            float in = al == 1u || al == 2u ? fmaxf(box_w - lw, 0.0f) * (al == 1u ? 0.5f : 1.0f) : 0.0f;
            emit_range(t, em, f, fb, start, end, box_x + in, base);
            lines++;
            base += pitch;
            start = next;
        } while (start < n);
        if (p1 >= len) break;
        p0 = p1 + 1;
    }
}

// The light that runs along a run (TextRun.sheen_at): each glyph takes as much of the lit ink as it is near its middle.
// SHEEN_REACH in text/sheen.blood is the same. Behind its middle it reaches TextRun.sheen_tail, where one is given.
static void light_glyphs(GlyphInst *g, uint32_t n, const TextRun *tr, float scale, float shift_px) {
    const float reach = 14.0f * scale;
    const float at = (tr->rect[0] + tr->sheen_at) * scale + shift_px;
    const float tail = tr->sheen_tail > 0.0f ? tr->sheen_tail * scale : reach;
    if (!isfinite(at)) return;
    const float lit[3] = { srgb_to_lin(tr->lit[0]), srgb_to_lin(tr->lit[1]), srgb_to_lin(tr->lit[2]) };
    for (uint32_t i = 0; i < n; i++) {
        const float past = at - (g[i].pos[0] + 0.5f * (float)g[i].size[0]);
        float k = 1.0f - fabsf(past) / (past > 0.0f ? tail : reach);
        if (k <= 0.0f || (float)g[i].color[3] < 0.0f) continue;
        for (int c = 0; c < 3; c++) g[i].color[c] = (_Float16)((float)g[i].color[c] + (lit[c] * (float)g[i].color[3] - (float)g[i].color[c]) * k);
    }
}

// The end of a run that melts (TextRun.melt_at): a letter that ends there or later is gone, one 44 points before is whole.
// MELT_REACH in text/melt.blood is the same.
static void melt_glyphs(GlyphInst *g, uint32_t n, const TextRun *tr, float scale, float shift_px) {
    const float reach = 44.0f * scale;
    const float at = (tr->rect[0] + tr->melt_at) * scale + shift_px;
    if (!isfinite(at)) return;
    for (uint32_t i = 0; i < n; i++) {
        float k = fmaxf((at - g[i].pos[0] - (float)g[i].size[0]) / reach, 0.0f);
        for (int c = 0; k < 1.0f && c < 4; c++) g[i].color[c] = (_Float16)((float)g[i].color[c] * k);
    }
}

// A run that is turned or scaled (TextRun.bend): its glyphs are the ones it rests with, moved about the run's top left
// after TextRun.shift has moved that. At zero bend each is on the very pixels it rests on.
static bool run_bend(const TextRun *tr, float bend[4]) {
    for (int k = 0; k < 4; k++) bend[k] = tr->bend[k];
    if (!isfinite(bend[0]) || !isfinite(bend[1]) || !isfinite(bend[2]) || !isfinite(bend[3])) memset(bend, 0, 4 * sizeof(float));
    return bend[0] != 0.0f || bend[1] != 0.0f || bend[2] != 0.0f || bend[3] != 0.0f;
}

static void bend_glyphs(GlyphInst *g, uint32_t n, const float bend[4], float ox, float oy) {
    for (uint32_t i = 0; i < n; i++) {
        float x = g[i].pos[0] - ox, y = g[i].pos[1] - oy;
        g[i].pos = (blood_f32x2){ g[i].pos[0] + bend[0] * x + bend[1] * y, g[i].pos[1] + bend[2] * x + bend[3] * y };
        g[i].bend = (blood_f16x4){ (_Float16)bend[0], (_Float16)bend[1], (_Float16)bend[2], (_Float16)bend[3] };
    }
}

// The level box round a run's box `r` once it is bent about its top left.
static void bend_box(float r[4], const float bend[4]) {
    float a = 1.0f + bend[0], b = bend[1], c = bend[2], d = 1.0f + bend[3];
    float cx = r[0] + 0.5f * (a * r[2] + b * r[3]), cy = r[1] + 0.5f * (c * r[2] + d * r[3]);
    float w = fabsf(a) * r[2] + fabsf(b) * r[3], h = fabsf(c) * r[2] + fabsf(d) * r[3];
    r[0] = cx - 0.5f * w; r[1] = cy - 0.5f * h; r[2] = w; r[3] = h;
}

uint32_t ui_text_shape(
    UiText *t,
    const TextRun *runs, uint32_t run_count,
    const uint8_t *text_bytes, uint64_t text_len,
    bool overlay,
    GlyphInst *out, uint32_t start, uint32_t cap,
    ClipRect *clips, uint32_t *clip_count, uint32_t clip_cap, uint32_t frame_clips
) {
    return ui_text_shape_band(t, runs, run_count, text_bytes, text_len, overlay,
        out, start, cap, clips, clip_count, clip_cap, frame_clips, -1);
}

uint32_t ui_text_shape_band(
    UiText *t,
    const TextRun *runs, uint32_t run_count,
    const uint8_t *text_bytes, uint64_t text_len,
    bool overlay,
    GlyphInst *out, uint32_t start, uint32_t cap,
    ClipRect *clips, uint32_t *clip_count, uint32_t clip_cap, uint32_t frame_clips,
    int32_t want_band
) {
    if (!t || !runs || !text_bytes || !out || want_band > (int32_t)UI_MAX_DRAW_BAND) return 0;
    Emit em = { .out = out, .n = start, .cap = cap };
    for (uint32_t i = 0; i < run_count; i++) {
        const TextRun *tr = &runs[i];
        if (((tr->align & UI_RUN_OVERLAY) != 0) != overlay) continue;
        if (want_band >= 0 && ui_run_band(tr) != (uint32_t)want_band) continue;
        // size_milli == 0 encodes a non-positive/NaN/Inf point size: draw zero pixels.
        if (tr->size_milli == 0u) continue;
        if (tr->byte_len == 0 || (uint64_t)tr->byte_off + (uint64_t)tr->byte_len > text_len) continue;
        if (!isfinite(tr->rect[0]) || !isfinite(tr->rect[1]) || !isfinite(tr->rect[2]) || !isfinite(tr->rect[3])) continue;
        if (!(tr->rect[2] > 1.0f) || !(tr->rect[3] > 1.0f) || tr->rgba[3] == 0) continue;

        // A run in motion is drawn TextRun.shift points from its rect.
        float shift_x = isfinite(tr->shift[0]) ? tr->shift[0] : 0.0f;
        float shift_y = isfinite(tr->shift[1]) ? tr->shift[1] : 0.0f;
        em.shift_x = shift_x * t->scale;
        em.shift_y = shift_y * t->scale;
        float bend[4];
        bool bent = run_bend(tr, bend);
        em.loose = !bent && isfinite(tr->loose) ? fminf(fmaxf((float)tr->loose, 0.0f), 1.0f) : 0.0f;
        em.size_milli = tr->size_milli;

        bool clip_indexed = (tr->align & UI_RUN_CLIP_INDEX) != 0u;
        bool banded = (tr->align & (UI_RUN_BANDED | UI_RUN_CLIP_INDEX)) == (UI_RUN_BANDED | UI_RUN_CLIP_INDEX);
        ClipRect ref_clip = { 0 };
        bool has_ref = false, scrolled = false;
        // Glyphs are clipped to the run's rect, where it is drawn, cut by its clip when it has one.
        float box[4] = { tr->rect[0] + shift_x, tr->rect[1] + shift_y, tr->rect[2], tr->rect[3] };
        if (bent) bend_box(box, bend);
        float cx = box[0], cy = box[1], cw = box[2], ch = box[3];
        if (clip_indexed) {
            uint32_t ref_ix = 0u;
            memcpy(&ref_ix, &tr->clip, sizeof(ref_ix));
            if (!(banded && ref_ix == UI_NO_CLIP)) {
                if (!clips || ref_ix >= frame_clips || ref_ix >= clip_cap) continue;
                ref_clip = clips[ref_ix];
                if (!isfinite(ref_clip.rect[0]) || !isfinite(ref_clip.rect[1]) ||
                    !isfinite(ref_clip.rect[2]) || !isfinite(ref_clip.rect[3])) continue;
                if (ref_clip.rect[0] != 0.0f || ref_clip.rect[1] != 0.0f || ref_clip.rect[2] != 0.0f || ref_clip.rect[3] != 0.0f) {
                    scrolled = self_clipped(tr, shift_x, ref_clip.rect);
                    if (scrolled && !bent) cw -= shift_x;
                    float x0 = fmaxf(cx, ref_clip.rect[0]), y0 = fmaxf(cy, ref_clip.rect[1]);
                    float x1 = fminf(cx + cw, ref_clip.rect[0] + ref_clip.rect[2]), y1 = fminf(cy + ch, ref_clip.rect[1] + ref_clip.rect[3]);
                    cx = x0; cy = y0; cw = fmaxf(0.0f, x1 - x0); ch = fmaxf(0.0f, y1 - y0);
                    has_ref = true;
                }
            }
        } else if (tr->clip[0] != 0.0f || tr->clip[1] != 0.0f || tr->clip[2] != 0.0f || tr->clip[3] != 0.0f) {
            if (!isfinite(tr->clip[0]) || !isfinite(tr->clip[1]) ||
                !isfinite(tr->clip[2]) || !isfinite(tr->clip[3])) continue;
            scrolled = self_clipped(tr, shift_x, tr->clip);
            if (scrolled && !bent) cw -= shift_x;
            float x0 = fmaxf(cx, tr->clip[0]), y0 = fmaxf(cy, tr->clip[1]);
            float x1 = fminf(cx + cw, tr->clip[0] + tr->clip[2]), y1 = fminf(cy + ch, tr->clip[1] + tr->clip[3]);
            cx = x0; cy = y0; cw = fmaxf(0.0f, x1 - x0); ch = fmaxf(0.0f, y1 - y0);
        }
        if (!isfinite(cx) || !isfinite(cy) || !(cw > 0.5f) || !(ch > 0.5f)) continue;
        // Every text run requires a clip slot; fail closed (drop) when the clip table is full.
        if (!clips || !clip_count || *clip_count >= clip_cap) continue;
        SizedFont *fb = get_font(t, FALLBACK_SLOT, tr->size_milli);
        SizedFont *f = get_font(t, tr->face, tr->size_milli);
        if (!f) continue;
        uint32_t slot = (*clip_count)++;
        uint32_t clip_ix = slot;
        if (has_ref) {
            clips[slot] = ui_clip_intersect_aabb(ref_clip, cx, cy, cw, ch);
        } else {
            clips[slot] = (ClipRect){
                .rect = { cx, cy, cw, ch },
                .radii = { 0.0f, 0.0f, 0.0f, 0.0f },
                .softs = { 0u, 0u, 0u, 0u },
            };
        }
        uint32_t pol = (tr->align & UI_RUN_ON_LIGHT) ? 1u : ((tr->align & UI_RUN_ON_DARK) ? 2u : 0u);
        em.clip_ix = clip_ix | (pol << 30);
        float a = (float)tr->rgba[3] / 255.0f;
        em.emoji_alpha = a * (1.0f - fminf(fmaxf((float)tr->faint, 0.0f), 1.0f));
        em.color = (blood_f16x4){
            (_Float16)(srgb_to_lin(tr->rgba[0]) * a), (_Float16)(srgb_to_lin(tr->rgba[1]) * a),
            (_Float16)(srgb_to_lin(tr->rgba[2]) * a), (_Float16)a,
        };
        // Making f may have evicted fb; the fallback is optional, so look it up once more.
        if (fb && !fb->used) fb = get_font(t, FALLBACK_SLOT, tr->size_milli);
        if (fb == f) fb = NULL;
        const uint8_t *s = text_bytes + tr->byte_off;
        uint32_t first = em.n;
        float size_pt = (float)tr->size_milli / 16.0f;
        if ((tr->align & UI_RUN_TRIM_CAP) == 0u && tr->rect[3] > size_pt * 2.2f) emit_wrapped(t, &em, f, fb, s, tr->byte_len, tr);
        else emit_line(t, &em, f, fb, s, tr->byte_len, tr, scrolled);
        GlyphInst *made = em.out + first;
        uint32_t count = em.n - first;
        if (tr->lit[3] != 0u) light_glyphs(made, count, tr, t->scale, em.shift_x);
        if (tr->melt_at > 0.0f) melt_glyphs(made, count, tr, t->scale, em.shift_x);
        if (bent) bend_glyphs(made, count, bend, (tr->rect[0] + shift_x) * t->scale, (tr->rect[1] + shift_y) * t->scale);
    }
    return em.n - start;
}

bool ui_text_take_dirty(UiText *t, uint32_t *y0, uint32_t *y1) {
    if (!t || t->dirty_y1 <= t->dirty_y0) return false;
    *y0 = t->dirty_y0;
    *y1 = t->dirty_y1 > UI_ATLAS_DIM ? UI_ATLAS_DIM : t->dirty_y1;
    t->dirty_y0 = UI_ATLAS_DIM;
    t->dirty_y1 = 0;
    return true;
}

const uint8_t *ui_text_atlas(const UiText *t) {
    return t ? t->atlas : NULL;
}

// Matches ui.engine.size_pt_to_milli in pkg/ui/gpu/abi.blood for finite sizes; invalid/non-finite sizes return 0.
static uint16_t ft_size_milli(float size_pt) {
    if (!(size_pt > 0.0f) || !isfinite(size_pt)) return 0u;
    if (size_pt >= 4095.9375f) return 65535u;
    long long sm = llround((double)size_pt * 16.0);
    if (sm < 1) sm = 1;
    return (uint16_t)sm;
}

bool ui_text_font_metrics(UiText *t, float size_pt, uint32_t face, float out[4]) {
    if (!t || !out) return false;
    uint16_t sm = ft_size_milli(size_pt);
    if (sm == 0u) return false;
    // Clamp out-of-range face slots to 0 so face == UI_FACE_SLOTS never selects FALLBACK_SLOT.
    uint32_t slot = face < UI_FACE_SLOTS ? face : 0u;
    SizedFont *f = get_font(t, slot, sm);
    if (!f) return false;
    float sc = (isfinite(t->scale) && t->scale > 0.0f) ? t->scale : 1.0f;
    float asc = f->ascent_px / sc;
    float desc = fmaxf(f->descent_px / sc, 0.0f);
    float line = fmaxf(f->line_px / sc, asc + desc);
    float lead = fmaxf(line - asc - desc, 0.0f);
    float cap = fmaxf(f->cap_px / sc, 0.0f);
    if (!isfinite(asc) || !(asc > 0.0f) || !isfinite(desc) || !isfinite(lead) || !isfinite(cap)) {
        return false;
    }
    out[0] = asc;
    out[1] = desc;
    out[2] = lead;
    out[3] = cap;
    return true;
}

#else
#include <errno.h>

UiText *ui_text_create(float scale) {
    (void)scale;
    errno = ENOSYS;
    return NULL;
}

void ui_text_destroy(UiText *t) {
    (void)t;
}

void ui_text_set_scale(UiText *t, float scale) {
    (void)t; (void)scale;
}

void ui_text_begin_frame(UiText *t) {
    (void)t;
}

bool ui_text_register_face(UiText *t, uint32_t face, const uint8_t *spec, uint64_t spec_len, uint32_t weight) {
    (void)t; (void)face; (void)spec; (void)spec_len; (void)weight;
    errno = ENOSYS;
    return false;
}

uint32_t ui_text_shape(
    UiText *t,
    const TextRun *runs, uint32_t run_count,
    const uint8_t *text_bytes, uint64_t text_len,
    bool overlay,
    GlyphInst *out, uint32_t start, uint32_t cap,
    ClipRect *clips, uint32_t *clip_count, uint32_t clip_cap, uint32_t frame_clips
) {
    return ui_text_shape_band(t, runs, run_count, text_bytes, text_len, overlay,
        out, start, cap, clips, clip_count, clip_cap, frame_clips, -1);
}

uint32_t ui_text_shape_band(
    UiText *t,
    const TextRun *runs, uint32_t run_count,
    const uint8_t *text_bytes, uint64_t text_len,
    bool overlay,
    GlyphInst *out, uint32_t start, uint32_t cap,
    ClipRect *clips, uint32_t *clip_count, uint32_t clip_cap, uint32_t frame_clips,
    int32_t want_band
) {
    (void)t; (void)runs; (void)run_count; (void)text_bytes; (void)text_len;
    (void)overlay; (void)out; (void)start; (void)cap;
    (void)clips; (void)clip_count; (void)clip_cap; (void)frame_clips; (void)want_band;
    errno = ENOSYS;
    return 0;
}

bool ui_text_take_dirty(UiText *t, uint32_t *y0, uint32_t *y1) {
    (void)t; (void)y0; (void)y1;
    errno = ENOSYS;
    return false;
}

const uint8_t *ui_text_atlas(const UiText *t) {
    (void)t;
    errno = ENOSYS;
    return NULL;
}

bool ui_text_font_metrics(UiText *t, float size_pt, uint32_t face, float out[4]) {
    (void)t; (void)size_pt; (void)face; (void)out;
    errno = ENOSYS;
    return false;
}
#endif
