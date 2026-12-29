// How large a picture is, for a window that draws none (pkg/ui/linux/picture_linux.c): read out of its first bytes.
#define _POSIX_C_SOURCE 200809L
#include "ui_linux.h"
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>

#define PICTURE_BYTES_MAX  (64u * 1024u * 1024u)
#define PICTURE_PIXELS_MAX (100.0 * 1000.0 * 1000.0)

static uint32_t be16(const uint8_t *p) { return (uint32_t)p[0] << 8 | p[1]; }
static uint32_t le16(const uint8_t *p) { return (uint32_t)p[1] << 8 | p[0]; }
static uint32_t be32(const uint8_t *p) { return be16(p) << 16 | be16(p + 2); }
static uint32_t le24(const uint8_t *p) { return (uint32_t)p[2] << 16 | le16(p); }

static uint64_t sized(double w, double h) {
    if (!(w >= 1.0) || !(h >= 1.0) || w * h > PICTURE_PIXELS_MAX) return UI_PICTURE_FAILED;
    return (uint64_t)w << 32 | (uint64_t)h;
}

// EXIF orientation of a JPEG's APP1, 1 when it has none: over 4 it lies on its side.
static uint32_t exif_turn(const uint8_t *p, size_t n) {
    if (n < 14u || memcmp(p, "Exif\0\0", 6) != 0) return 1u;
    p += 6; n -= 6;
    bool le = p[0] == 'I';
    uint32_t at = le ? le16(p + 4) | le16(p + 6) << 16 : be32(p + 4);
    if (at > n || n - at < 2u) return 1u;
    uint32_t count = le ? le16(p + at) : be16(p + at);
    for (uint32_t i = 0; i < count && (size_t)at + 2u + (size_t)(i + 1u) * 12u <= n; i++) {
        const uint8_t *e = p + at + 2u + i * 12u;
        if ((le ? le16(e) : be16(e)) == 0x0112u) return le ? le16(e + 8) : be16(e + 8);
    }
    return 1u;
}

static uint64_t jpeg_size(const uint8_t *p, size_t n) {
    uint32_t turn = 1u;
    size_t i = 2;
    while (i + 4u <= n) {
        if (p[i] != 0xFFu) return UI_PICTURE_FAILED;
        uint8_t mark = p[i + 1u];
        if (mark == 0xFFu) { i++; continue; }
        size_t len = be16(p + i + 2u);
        if (len < 2u || i + 2u + len > n) return UI_PICTURE_FAILED;
        if (mark == 0xE1u) turn = exif_turn(p + i + 4u, len - 2u);
        if (mark >= 0xC0u && mark <= 0xCFu && mark != 0xC4u && mark != 0xC8u && mark != 0xCCu && len >= 7u) {
            uint32_t h = be16(p + i + 5u), w = be16(p + i + 7u);
            return turn > 4u ? sized(h, w) : sized(w, h);
        }
        i += 2u + len;
    }
    return UI_PICTURE_FAILED;
}

static uint64_t webp_size(const uint8_t *p, size_t n) {
    if (n < 30u) return UI_PICTURE_FAILED;
    if (memcmp(p + 12, "VP8X", 4) == 0) return sized(le24(p + 24) + 1u, le24(p + 27) + 1u);
    if (memcmp(p + 12, "VP8 ", 4) == 0) return sized(le16(p + 26) & 0x3FFFu, le16(p + 28) & 0x3FFFu);
    if (memcmp(p + 12, "VP8L", 4) == 0) {
        uint32_t bits = le16(p + 21) | le16(p + 23) << 16;
        return sized((bits & 0x3FFFu) + 1u, ((bits >> 14) & 0x3FFFu) + 1u);
    }
    return UI_PICTURE_FAILED;
}

// The value of attribute `name` in the tag at `tag`, or NULL.
static const char *attr(const char *tag, const char *name) {
    const char *end = strchr(tag, '>');
    size_t len = strlen(name);
    for (const char *at = strstr(tag, name); at && end && at < end; at = strstr(at + 1, name)) {
        const char *v = at + len;
        if (strchr(" \t\r\n", at[-1]) && v[0] == '=' && (v[1] == '"' || v[1] == '\'')) return v + 2;
    }
    return NULL;
}

// An SVG is as large as its width and height, else as its viewBox.
static uint64_t svg_size(const char *text) {
    const char *tag = strstr(text, "<svg");
    if (!tag) return UI_PICTURE_FAILED;
    const char *w = attr(tag, "width"), *h = attr(tag, "height"), *box = attr(tag, "viewBox");
    char *wend = NULL, *hend = NULL;
    double wide = w ? strtod(w, &wend) : 0.0, high = h ? strtod(h, &hend) : 0.0;
    if (wide > 0.0 && high > 0.0 && *wend != '%' && *hend != '%') return sized(wide, high);
    if (!box) return UI_PICTURE_FAILED;
    char *at = (char *)(uintptr_t)box;
    double v[4] = {0};
    for (int i = 0; i < 4; i++) {
        while (*at == ' ' || *at == ',') at++;
        v[i] = strtod(at, &at);
    }
    return sized(v[2], v[3]);
}

// `text` ends with a NUL that `n` does not count.
static uint64_t size_in(const uint8_t *p, size_t n) {
    if (n >= 24u && memcmp(p, "\x89PNG\r\n\x1a\n", 8) == 0) return sized(be32(p + 16), be32(p + 20));
    if (n >= 10u && memcmp(p, "GIF8", 4) == 0) return sized(le16(p + 6), le16(p + 8));
    if (n >= 4u && p[0] == 0xFFu && p[1] == 0xD8u) return jpeg_size(p, n);
    if (n >= 16u && memcmp(p, "RIFF", 4) == 0 && memcmp(p + 8, "WEBP", 4) == 0) return webp_size(p, n);
    size_t i = n > 3u && memcmp(p, "\xEF\xBB\xBF", 3) == 0 ? 3u : 0u;
    while (i < n && strchr(" \t\r\n", p[i]) && p[i]) i++;
    uint64_t size = i < n && p[i] == '<' ? svg_size((const char *)p + i) : UI_PICTURE_FAILED;
    return size == UI_PICTURE_FAILED ? size : size | UI_PICTURE_DRAWN;
}

static int b64(uint8_t c) {
    if (c >= 'A' && c <= 'Z') return c - 'A';
    if (c >= 'a' && c <= 'z') return c - 'a' + 26;
    if (c >= '0' && c <= '9') return c - '0' + 52;
    return c == '+' ? 62 : c == '/' ? 63 : -1;
}

static uint64_t data_size(const uint8_t *src, size_t len) {
    const uint8_t *comma = memchr(src, ',', len < 256u ? len : 256u);
    if (!comma || comma - src < 7 || memcmp(comma - 7, ";base64", 7) != 0 || len / 4u * 3u > PICTURE_BYTES_MAX) return UI_PICTURE_FAILED;
    uint8_t *bytes = malloc(len / 4u * 3u + 4u);
    if (!bytes) return UI_PICTURE_FAILED;
    size_t n = 0;
    uint32_t held = 0, bits = 0;
    for (const uint8_t *p = comma + 1; p < src + len; p++) {
        int v = b64(*p);
        if (v < 0) continue;
        held = held << 6 | (uint32_t)v;
        bits += 6u;
        if (bits >= 8u) { bits -= 8u; bytes[n++] = (uint8_t)(held >> bits); }
    }
    bytes[n] = 0;
    uint64_t size = size_in(bytes, n);
    free(bytes);
    return size;
}

// file://, its %xx undone, or a path as it is.
static bool path_of(const uint8_t *src, size_t len, char out[4096]) {
    bool url = len > 7u && memcmp(src, "file://", 7) == 0;
    if (url) { src += 7; len -= 7u; }
    if (len == 0u || len >= 4096u || src[0] != '/' || memchr(src, 0, len)) return false;
    size_t n = 0;
    for (size_t i = 0; i < len; i++) {
        char hex[3] = { 0 };
        char *end = NULL;
        if (url && src[i] == '%' && i + 2u < len) {
            memcpy(hex, src + i + 1u, 2);
            long c = strtol(hex, &end, 16);
            if (end == hex + 2 && c > 0) { out[n++] = (char)c; i += 2u; continue; }
        }
        out[n++] = (char)src[i];
    }
    out[n] = 0;
    return true;
}

uint64_t ui_picture_size_of(const uint8_t *src, uint64_t len) {
    if (!src || len == 0uLL || len > PICTURE_BYTES_MAX * 2uLL) return UI_PICTURE_FAILED;
    if (len > 5u && memcmp(src, "data:", 5) == 0) return data_size(src, (size_t)len);
    char path[4096];
    struct stat is;
    if (!path_of(src, (size_t)len, path) || stat(path, &is) != 0 || !S_ISREG(is.st_mode) || is.st_size <= 0 || is.st_size > (off_t)PICTURE_BYTES_MAX) return UI_PICTURE_FAILED;
    FILE *f = fopen(path, "rb");
    if (!f) return UI_PICTURE_FAILED;
    uint8_t *bytes = malloc((size_t)is.st_size + 1u);
    size_t n = bytes ? fread(bytes, 1, (size_t)is.st_size, f) : 0u;
    fclose(f);
    if (bytes) bytes[n] = 0;
    uint64_t size = n > 0u ? size_in(bytes, n) : UI_PICTURE_FAILED;
    free(bytes);
    return size;
}
