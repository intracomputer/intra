// How large a picture is, for a window that draws none (pkg/ui/linux/picture_linux.c): read out of its first bytes.
#define _POSIX_C_SOURCE 200809L
#include "ui_linux.h"
#include <dlfcn.h>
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

// The bytes of a data:...;base64, address, with a NUL after them that `*n` does not count; NULL for another.
static uint8_t *data_bytes(const uint8_t *src, size_t len, size_t *n) {
    const uint8_t *comma = memchr(src, ',', len < 256u ? len : 256u);
    if (!comma || comma - src < 7 || memcmp(comma - 7, ";base64", 7) != 0 || len / 4u * 3u > PICTURE_BYTES_MAX) return NULL;
    uint8_t *bytes = malloc(len / 4u * 3u + 4u);
    if (!bytes) return NULL;
    size_t at = 0;
    uint32_t held = 0, bits = 0;
    for (const uint8_t *p = comma + 1; p < src + len; p++) {
        int v = b64(*p);
        if (v < 0) continue;
        held = held << 6 | (uint32_t)v;
        bits += 6u;
        if (bits >= 8u) { bits -= 8u; bytes[at++] = (uint8_t)(held >> bits); }
    }
    bytes[at] = 0;
    *n = at;
    return bytes;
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

// The bytes `src` names, with a NUL after them that `*n` does not count; NULL when they can't be read.
static uint8_t *bytes_of(const uint8_t *src, uint64_t len, size_t *n) {
    *n = 0;
    if (!src || len == 0uLL || len > PICTURE_BYTES_MAX * 2uLL) return NULL;
    if (len > 5u && memcmp(src, "data:", 5) == 0) return data_bytes(src, (size_t)len, n);
    char path[4096];
    struct stat is;
    if (!path_of(src, (size_t)len, path) || stat(path, &is) != 0 || !S_ISREG(is.st_mode) || is.st_size <= 0 || is.st_size > (off_t)PICTURE_BYTES_MAX) return NULL;
    FILE *f = fopen(path, "rb");
    if (!f) return NULL;
    uint8_t *bytes = malloc((size_t)is.st_size + 1u);
    *n = bytes ? fread(bytes, 1, (size_t)is.st_size, f) : 0u;
    fclose(f);
    if (bytes) bytes[*n] = 0;
    return bytes;
}

uint64_t ui_picture_size_of(const uint8_t *src, uint64_t len) {
    size_t n = 0;
    uint8_t *bytes = bytes_of(src, len, &n);
    uint64_t size = n > 0u ? size_in(bytes, n) : UI_PICTURE_FAILED;
    free(bytes);
    return size;
}

// ---- The pixels, by gdk-pixbuf, which comes with the GTK the browser asks for. It is opened, not linked: what only
// measures needs none of it.

typedef struct {
    void *(*loader_new)(void);
    void (*set_size)(void *, int, int);
    int (*write)(void *, const uint8_t *, size_t, void **);
    int (*close)(void *, void **);
    void *(*pixbuf)(void *);
    void *(*upright)(void *);
    void *(*scaled)(const void *, int, int, int);
    int (*width)(const void *), (*height)(const void *), (*channels)(const void *), (*rowstride)(const void *);
    const uint8_t *(*pixels)(const void *);
    void (*unref)(void *);
} Decoder;

static const Decoder *decoder(void) {
    static Decoder d;
    static int state;  // 0 not asked, 1 here, -1 not here
    if (state) return state > 0 ? &d : NULL;
    state = -1;
    void *pix = dlopen("libgdk_pixbuf-2.0.so.0", RTLD_NOW | RTLD_LOCAL), *object = dlopen("libgobject-2.0.so.0", RTLD_NOW | RTLD_LOCAL);
    if (!pix || !object) {
        fprintf(stderr, "ui linux: no gdk-pixbuf, so pictures stay empty\n");
        return NULL;
    }
    struct { void **at; const char *name; } all[] = {
        { (void **)&d.loader_new, "gdk_pixbuf_loader_new" }, { (void **)&d.set_size, "gdk_pixbuf_loader_set_size" },
        { (void **)&d.write, "gdk_pixbuf_loader_write" }, { (void **)&d.close, "gdk_pixbuf_loader_close" },
        { (void **)&d.pixbuf, "gdk_pixbuf_loader_get_pixbuf" }, { (void **)&d.upright, "gdk_pixbuf_apply_embedded_orientation" },
        { (void **)&d.scaled, "gdk_pixbuf_scale_simple" }, { (void **)&d.width, "gdk_pixbuf_get_width" },
        { (void **)&d.height, "gdk_pixbuf_get_height" }, { (void **)&d.channels, "gdk_pixbuf_get_n_channels" },
        { (void **)&d.rowstride, "gdk_pixbuf_get_rowstride" }, { (void **)&d.pixels, "gdk_pixbuf_read_pixels" },
    };
    for (size_t i = 0; i < sizeof(all) / sizeof(all[0]); i++)
        if (!(*all[i].at = dlsym(pix, all[i].name))) return NULL;
    if (!(*(void **)&d.unref = dlsym(object, "g_object_unref"))) return NULL;
    state = 1;
    return &d;
}

// Points of the picture for a pixel of the box (mac/metal_mac.m `picture_scale`).
static double picture_scale(double nw, double nh, double w, double h, uint32_t fit, const float part[4], bool still, double most) {
    if (fit == UI_PICTURE_PART) return fmax(w / (nw * fmax(part[2], 1e-6)), h / (nh * fmax(part[3], 1e-6)));
    double by = fit == UI_PICTURE_OVER ? fmax(w / nw, h / nh) : fmin(w / nw, h / nh);
    return fit == UI_PICTURE_OWN && still ? fmin(by, most) : by;
}

uint64_t ui_picture_draw(const uint8_t *src, uint64_t len, uint32_t w, uint32_t h, uint32_t fit, const float part[4], double most, uint8_t *rgba) {
    const Decoder *d = decoder();
    size_t n = 0;
    uint8_t *bytes = d ? bytes_of(src, len, &n) : NULL;
    if (n == 0u) { free(bytes); return UI_PICTURE_FAILED; }
    uint64_t said = size_in(bytes, n);
    bool drawn = said != UI_PICTURE_FAILED && (said & UI_PICTURE_DRAWN) != 0u;
    double nw = said == UI_PICTURE_FAILED ? 0.0 : (double)(said >> 32), nh = said == UI_PICTURE_FAILED ? 0.0 : (double)(said & 0x3FFFFFFFu);
    void *loader = d->loader_new();
    // Lines and fills are drawn at the size they are shown.
    if (loader && drawn) {
        double by = picture_scale(nw, nh, w, h, fit, part, false, most);
        d->set_size(loader, (int)fmin(fmax(nw * by, 1.0), 8192.0), (int)fmin(fmax(nh * by, 1.0), 8192.0));
    }
    bool read = loader && d->write(loader, bytes, n, NULL);
    if (loader) read = d->close(loader, NULL) && read;
    free(bytes);
    void *plain = read ? d->pixbuf(loader) : NULL;
    void *still = plain ? d->upright(plain) : NULL;
    uint64_t size = UI_PICTURE_FAILED;
    if (still) {
        if (!drawn) { nw = d->width(still); nh = d->height(still); }
        double by = picture_scale(nw, nh, w, h, fit, part, !drawn, most);
        int sw = (int)fmin(fmax(round(nw * by), 1.0), 16384.0), sh = (int)fmin(fmax(round(nh * by), 1.0), 16384.0);
        void *sized_one = nw * nh <= PICTURE_PIXELS_MAX && (double)sw * sh <= PICTURE_PIXELS_MAX ? d->scaled(still, sw, sh, 2 /* bilinear */) : NULL;
        if (sized_one) {
            long ox = lround(((double)w - sw) * 0.5), oy = lround(((double)h - sh) * 0.5);
            if (fit == UI_PICTURE_PART) { ox = lround(-part[0] * nw * by); oy = lround(-part[1] * nh * by); }
            int channels = d->channels(sized_one), row = d->rowstride(sized_one);
            const uint8_t *from = d->pixels(sized_one);
            bool clear = false;
            memset(rgba, 0, (size_t)w * h * 4u);
            for (uint32_t y = 0; y < h; y++) {
                long fy = (long)y - oy;
                if (fy < 0 || fy >= sh) continue;
                for (uint32_t x = 0; x < w; x++) {
                    long fx = (long)x - ox;
                    if (fx < 0 || fx >= sw) continue;
                    const uint8_t *p = from + (size_t)fy * (size_t)row + (size_t)fx * (size_t)channels;
                    uint8_t *to = rgba + ((size_t)y * w + x) * 4u;
                    memcpy(to, p, 3);
                    to[3] = channels == 4 ? p[3] : 255u;
                    if (to[3] != 255u) clear = true;
                }
            }
            size = (uint64_t)fmin(nw, (double)(UINT32_MAX - 1u)) << 32 | (uint64_t)fmin(nh, (double)(UI_PICTURE_CLEAR - 1u)) | (drawn ? UI_PICTURE_DRAWN : 0u) | (clear ? UI_PICTURE_CLEAR : 0u);
            d->unref(sized_one);
        }
        d->unref(still);
    }
    if (loader) d->unref(loader);
    return size;
}
