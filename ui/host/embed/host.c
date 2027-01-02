// The library's side on Linux and Windows, where mac/*.m is the Mac's: the names Chromium's loader finds (mac/abi.m), and what mac/host.m
// does after each step. We have no window, display or events of our own: Chromium owns them, shows the frames we hand it as
// a layer above its page, and gives us the input (README.md). Every call is on one thread.
#include <errno.h>
#include <math.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "os.h"
#include "../shell.h"

// Blood UI's own (ui/blood-ui: linux/shell_linux.c, ui_host_abi_gen.h). Blood lets no package include another's headers.
uint64_t blood_ui_embed(uint64_t w_pt, uint64_t h_pt, uint64_t scale_milli);
uint64_t blood_ui_embed_resize(uint64_t host, uint64_t w_pt, uint64_t h_pt, uint64_t scale_milli);
uint64_t blood_ui_embed_cursor(uint64_t host);
uint64_t blood_ui_embed_frames(uint64_t host);
uint64_t blood_ui_embed_copied(uint64_t host, uint8_t *out, uint64_t cap);
uint64_t blood_ui_post_event(uint64_t host, uint64_t kind, uint64_t mods, int64_t a, int64_t b);
uint64_t blood_ui_read_pixels(uint64_t host, uint8_t *dst, uint64_t dst_cap);
uint64_t blood_ui_screenshot(uint64_t surface, const uint8_t *path, uint64_t path_len);
enum { EV_TICK = 1 };

// door.blood
bool shell_named(uint64_t shell, const uint8_t *key, size_t n, float *out, size_t four);
uint64_t shell_said(uint64_t shell, uint8_t *out, size_t cap);
uint64_t shell_seen(uint64_t shell, uint8_t *out, size_t cap);

// What `gpui_shell_step` answers, one bit each.
enum { STEP_FRAME = 1, STEP_COPIED = 2, STEP_PASTE = 4, STEP_MINIMIZE = 8, STEP_MAXIMIZE = 16, STEP_CLOSE = 32, STEP_HAND = 64 };
// What the browser can be handed: a bit of `gpui_shell_takes` each, and what `gpui_shell_handed` says it is.
enum { HAND_PICTURE = 1, HAND_FILE = 2, HAND_DRAG = 4 };

typedef void (*TellFn)(void *ctx, const char *json);

// A page that shows, as last told: where, how wide it is laid out and how wide it shows, and its corners.
typedef struct { int tab, x, y, wide, shown, h; float round; } Place;

// The pages that are not tabs', by kind, as the host asks for them: a chat's own, Preview's sites, apps.
enum { KIND_WEB, KIND_SITE, KIND_APP, KINDS, WEBS_MOST = 32 };
// What shows of one, and how round its bottom corners are while its own end shows.
typedef struct { float x, y, w, h, round; } Hole;

typedef struct {
    uint64_t surface, shell;
    TellFn tell;
    void *tell_ctx;
    double w, h, scale;   // points, points, pixels for a point
    ShellLook look;
    Place places[SHELL_PAGES_MOST];  // the pages that show, from the left
    size_t shown, used;   // how many, and which one is in use
    Hole holes[KINDS * WEBS_MOST];  // where a page that is not a tab's shows
    size_t holed;
    float fits_w, fits_h;  // how large the window is to be, 0 when as the person has it
    uint64_t frames;      // the last one the host has read
    double wait, due;     // seconds, and when that is over, 0 for never
    bool hidden, paste;
    uint32_t window;      // what one of the window's three asked: 1 minimize, 2 maximize, 3 close
    struct { Choice *dialog; uint32_t what; } choosing[4];  // the desktop's dialogs that are open, and what for
    // What the desktop was asked and has not answered, in the order it was asked. No errand: it could not be asked.
    struct { Errand *errand; uint32_t what; } *errands;
    size_t errand_n;
    // What the browser does for us that we can't (`gpui_shell_takes`), and what waits for it to fetch.
    uint64_t takes;
    struct Hand { uint32_t kind; uint8_t *data; size_t n; } *hands;
    size_t hand_n;
    char parent[256];     // the window, as the desktop's dialogs are told of it
} Shell;

static void tick(Shell *s) { blood_ui_post_event(s->surface, EV_TICK, 0, 0, 0); }

// ---- The names mac/abi.m answers to (chromium.blood).

void *shell_abi_create(void *parent) {
    // An NSView on the Mac. There is nothing to be given here: Chromium composites what `gpui_shell_frame` hands it.
    (void)parent;
    Shell *s = calloc(1, sizeof *s);
    if (!s) return NULL;
    s->w = 1100;
    s->h = 700;
    s->scale = 1;
    s->surface = blood_ui_embed((uint64_t)s->w, (uint64_t)s->h, 1000);
    char fonts[PATH_BYTES], root[PATH_BYTES];
    os_beside(fonts, sizeof fonts, "fonts");
    os_root(root, sizeof root);
    if (s->surface)
        s->shell = shell_open(s->surface, (float)s->w, (float)s->h, (const uint8_t *)fonts, strlen(fonts), false, false, os_fresh(root),
                              (const uint8_t *)root, strlen(root));
    if (!s->shell) {
        fprintf(stderr, "intra: the window did not open: is there a driver for the graphics card?\n");
        free(s);
        return NULL;
    }
    tick(s);
    return s;
}

// As mac/host.m's tellPages.
static void tell_pages(const Shell *s) {
    if (!s->tell) return;
    char json[64 + SHELL_PAGES_MOST * 96];
    int n = snprintf(json, sizeof json, "{\"type\":\"pages\",\"used\":%zu,\"pages\":[", s->used);
    for (size_t i = 0; i < s->shown; i++) {
        const Place *p = &s->places[i];
        n += snprintf(json + n, sizeof json - (size_t)n, "%s{\"tab\":\"%d\",\"x\":%d,\"y\":%d,\"w\":%d,\"h\":%d}",
                      i ? "," : "", p->tab, p->x, p->y, p->wide, p->h);
    }
    snprintf(json + n, sizeof json - (size_t)n, "]}");
    s->tell(s->tell_ctx, json);
}

// As mac/host.m's setPlaces: each page's place in the window, and while the sidebar slides it keeps the width it had. The one in
// use is the last one that was, while something of ours is.
static void set_places(Shell *s, const ShellPage *rows, uint64_t count) {
    Place places[SHELL_PAGES_MOST];
    memset(places, 0, sizeof places);
    size_t n = 0, used = SIZE_MAX, last = SIZE_MAX;
    for (uint64_t i = 0; i < count; i++) {
        const ShellPage *row = &rows[i];
        float x = (float)row->x, y = (float)row->y, w = (float)row->w, h = (float)row->h;
        float x1 = fminf(ceilf(x + w), (float)s->w), y1 = fminf(ceilf(y + h), (float)s->h);
        x = fmaxf(floorf(x), 0);
        y = fmaxf(floorf(y), 0);
        if (!(w > 0 && h > 0 && x1 > x && y1 > y)) continue;
        Place *p = &places[n];
        p->tab = (int)row->tab;
        p->x = (int)x;
        p->y = (int)y;
        p->shown = (int)(x1 - x);
        p->wide = row->wide > 0 ? (int)ceil(row->wide) : p->shown;
        p->h = (int)(y1 - y);
        p->round = (float)row->round;
        if (row->used) used = n;
        if (s->used < s->shown && s->places[s->used].tab == p->tab) last = n;
        n++;
    }
    if (used == SIZE_MAX) used = last == SIZE_MAX ? 0 : last;
    bool moved = n != s->shown || used != s->used || memcmp(places, s->places, sizeof places);
    memcpy(s->places, places, sizeof places);
    s->shown = n;
    s->used = used;
    if (moved) tell_pages(s);
}

void shell_abi_listen(Shell *s, TellFn fn, void *ctx) {
    s->tell = fn;
    s->tell_ctx = ctx;
    tell_pages(s);
}

int32_t shell_abi_aim(Shell *s, const char *url, const char *token, const char *app) {
    if (!url || !token) return -1;
    if (!app) app = "";
    bool ok = shell_aim(s->shell, (const uint8_t *)url, strlen(url), (const uint8_t *)token, strlen(token), (const uint8_t *)app, strlen(app));
    tick(s);
    return ok ? 0 : -1;
}

int32_t shell_abi_picture(Shell *s, const char *png) {
    return blood_ui_screenshot(s->surface, (const uint8_t *)png, strlen(png)) ? 0 : -1;
}

void shell_abi_destroy(Shell *s) {
    for (size_t i = 0; i < sizeof s->choosing / sizeof *s->choosing; i++) os_unchoose(s->choosing[i].dialog);
    for (size_t i = 0; i < s->errand_n; i++) os_unrun(s->errands[i].errand);
    free(s->errands);
    for (size_t i = 0; i < s->hand_n; i++) free(s->hands[i].data);
    free(s->hands);
    shell_close(s->shell);
    free(s);
}

// The window's size in points and its pixels for a point. On the Mac the view follows its parent by itself.
void shell_abi_bounds(Shell *s, double w, double h, double scale) {
    if (!(w >= 1 && h >= 1 && scale >= 0.5 && w <= 16384 && h <= 16384 && scale <= 8)) return;
    s->w = floor(w);
    s->h = floor(h);
    s->scale = scale;
    blood_ui_embed_resize(s->surface, (uint64_t)s->w, (uint64_t)s->h, (uint64_t)llround(scale * 1000));
}

// ---- What only a host that composites us calls (embed.blood gives each its name). Mac: AppKit does these itself (mac/host.m).

// One event in the words of ui_host_abi.h (kind, mods, a, b), with a point in sixteenths of a point.
void shell_embed_input(Shell *s, uint32_t kind, uint32_t mods, int32_t a, int32_t b) {
    blood_ui_post_event(s->surface, kind, mods, a, b);
}

// ---- Files, folders and the person's own browser, as mac/files.m answers them: {"name", "type", "data"} and the like.

// A message takes 10 MB (composer/attach.blood). What is past it goes over as its size alone, never read.
enum { MOST = 10 * 1024 * 1024 };
// A picture for the clipboard takes what Chromium's decoder does (data_decoder::kDefaultMaxSizeInBytes).
enum { MOST_PICTURE = 128 * 1024 * 1024 };

// Text that grows. One that found no memory stays empty, and is answered as a failure.
typedef struct { char *at; size_t n, room; bool lost; } Text;

static void put(Text *t, const char *from, size_t n) {
    if (t->lost) return;
    if (t->n + n + 1 > t->room) {
        size_t room = (t->n + n + 1) * 2;
        char *more = realloc(t->at, room);
        if (!more) { t->lost = true; return; }
        t->at = more;
        t->room = room;
    }
    memcpy(t->at + t->n, from, n);
    t->n += n;
    t->at[t->n] = 0;
}

static void say(Text *t, const char *words) { put(t, words, strlen(words)); }

static void say_string(Text *t, const char *from, size_t n) {
    say(t, "\"");
    for (size_t i = 0; i < n; i++) {
        uint8_t c = (uint8_t)from[i];
        char code[8];
        if (c == '"' || c == '\\') { code[0] = '\\'; code[1] = (char)c; put(t, code, 2); }
        else if (c < 0x20) { snprintf(code, sizeof code, "\\u%04x", c); say(t, code); }
        else put(t, from + i, 1);
    }
    say(t, "\"");
}

static void say_base64(Text *t, const uint8_t *from, size_t n) {
    static const char digits[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    for (size_t i = 0; i < n; i += 3) {
        uint32_t v = (uint32_t)from[i] << 16 | (i + 1 < n ? (uint32_t)from[i + 1] << 8 : 0) | (i + 2 < n ? from[i + 2] : 0);
        char four[4] = { digits[v >> 18], digits[v >> 12 & 63], i + 1 < n ? digits[v >> 6 & 63] : '=', i + 2 < n ? digits[v & 63] : '=' };
        put(t, four, 4);
    }
}

// The kinds a screen tells apart, by the name's end: the one way, and the other for a picture that is saved.
static const struct { const char *ending, *type; } kinds[] = {
    { "png", "image/png" }, { "jpg", "image/jpeg" }, { "jpeg", "image/jpeg" }, { "gif", "image/gif" }, { "webp", "image/webp" },
    { "svg", "image/svg+xml" }, { "heic", "image/heic" }, { "bmp", "image/bmp" }, { "pdf", "application/pdf" }, { "json", "application/json" },
    { "txt", "text/plain" }, { "md", "text/markdown" }, { "csv", "text/csv" }, { "html", "text/html" }, { "mp4", "video/mp4" },
    { "mov", "video/quicktime" }, { "webm", "video/webm" }, { "mp3", "audio/mpeg" }, { "zip", "application/zip" },
};

static const char *type_of(const char *name) {
    const char *dot = strrchr(name, '.');
    for (size_t i = 0; dot && i < sizeof kinds / sizeof *kinds; i++) {
        const char *a = dot + 1, *b = kinds[i].ending;
        while (*a && (*a | 32) == *b) a++, b++;
        if (!*a && !*b) return kinds[i].type;
    }
    return "";
}

static const char *named(const char *path) {
    const char *name = path;
    for (const char *p = path; *p; p++)
        if (os_slash(*p)) name = p + 1;
    return name;
}

// The bytes of a file, at most `most`; NULL when it can't be read. `*size` is what the file holds.
static uint8_t *whole(const char *path, size_t most, size_t *size) {
    *size = 0;
    FILE *f = os_read(path);
    if (!f) return NULL;
    uint8_t *data = NULL;
    long end = fseek(f, 0, SEEK_END) ? -1 : ftell(f);
    if (end >= 0) {
        *size = (size_t)end;
        if ((size_t)end <= most && !fseek(f, 0, SEEK_SET) && (data = malloc((size_t)end + 1)) && fread(data, 1, (size_t)end, f) != (size_t)end) {
            free(data);
            data = NULL;
        }
    }
    fclose(f);
    return data;
}

// What the person chose, as the screen that asked takes it. `paths` are each ended by a NUL, then one more.
static void chosen(Shell *s, uint32_t what, const char *paths) {
    Text t = { 0 };
    if (what == SHELL_FILES_SHOW) {
        say(&t, "{\"url\":\"");
        // A drive's path has no slash of its own before it, and a server's has one too many.
        if (*paths) say(&t, paths[0] != '/' ? "file:///" : paths[1] == '/' ? "file:" : "file://");
        for (const char *p = paths; *p; p++) {
            char code[4];
            if ((*p >= 'a' && *p <= 'z') || (*p >= 'A' && *p <= 'Z') || (*p >= '0' && *p <= '9') || strchr("/-._~:", *p)) put(&t, p, 1);
            else { snprintf(code, sizeof code, "%%%02X", (uint8_t)*p); say(&t, code); }
        }
        say(&t, "\"}");
    } else {
        size_t taken = 0;
        say(&t, "{\"files\":[");
        for (const char *p = paths; *p; p += strlen(p) + 1) {
            size_t size = 0;
            uint8_t *data = whole(p, MOST - taken, &size);
            const char *name = named(p), *type = type_of(name);
            say(&t, p == paths ? "{\"name\":" : ",{\"name\":");
            say_string(&t, name, strlen(name));
            say(&t, ",\"type\":");
            say_string(&t, type, strlen(type));
            say(&t, ",\"data\":\"");
            if (data) { say_base64(&t, data, size); taken += size; }
            say(&t, "\"");
            if (!data && size > MOST - taken) {
                char over[48];
                snprintf(over, sizeof over, ",\"size\":%zu", size > MOST ? size : (size_t)MOST + 1);
                say(&t, over);
            }
            say(&t, "}");
            free(data);
        }
        say(&t, "]}");
    }
    shell_gives(s->shell, what, (const uint8_t *)(t.lost ? "" : t.at), t.lost ? 0 : t.n);
    free(t.at);
}

static int nibble(char h) { return h >= '0' && h <= '9' ? h - '0' : h >= 'a' && h <= 'f' ? h - 'a' + 10 : h >= 'A' && h <= 'F' ? h - 'A' + 10 : -1; }

static uint32_t four(const char *p) {
    uint32_t v = 0;
    for (int i = 0; i < 4; i++) {
        if (nibble(p[i]) < 0) return 0;
        v = v << 4 | (uint32_t)nibble(p[i]);
    }
    return v;
}

// The string under `key` in the JSON a screen wrote (`{"src":"…","name":"…"}`), unescaped: yours to free, "" for none.
static char *field(const char *json, const char *key) {
    Text t = { 0 };
    char find[32];
    snprintf(find, sizeof find, "\"%s\":\"", key);
    const char *p = strstr(json, find);
    for (p = p ? p + strlen(find) : ""; *p && *p != '"'; p++) {
        if (*p != '\\' || !p[1]) { put(&t, p, 1); continue; }
        p++;
        if (*p != 'u') {
            char c = *p == 'n' ? '\n' : *p == 't' ? '\t' : *p == 'r' ? '\r' : *p == 'b' ? '\b' : *p == 'f' ? '\f' : *p;
            put(&t, &c, 1);
            continue;
        }
        uint32_t c = four(p + 1);
        if (!c) break;
        p += 4;
        if (c >= 0xd800 && c < 0xdc00 && p[1] == '\\' && p[2] == 'u') {
            c = 0x10000 + ((c - 0xd800) << 10) + (four(p + 3) - 0xdc00);
            p += 6;
        }
        char u[4];
        int n = c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4;
        for (int i = n - 1; i > 0; i--, c >>= 6) u[i] = (char)(0x80 | (c & 63));
        u[0] = (char)(n == 1 ? c : (0xf00 >> n & 0xff) | c);
        put(&t, u, (size_t)n);
    }
    return t.at ? t.at : calloc(1, 1);
}

// A file by its path or its address; "" for anything else.
static const char *local(const char *src) {
    if (os_absolute(src)) return src;
    if (strncmp(src, "file:///", 8)) return "";
    // The address's third slash is the path's own, but for a drive's.
    return os_absolute(src + 7) ? src + 7 : os_absolute(src + 8) ? src + 8 : "";
}

// The bytes a `data:…;base64,…` address holds; NULL for any other.
static uint8_t *from_data(const char *src, size_t *size) {
    const char *p = strncmp(src, "data:", 5) ? NULL : strstr(src, ";base64,");
    if (!p) return NULL;
    p += 8;
    uint8_t *data = malloc(strlen(p) / 4 * 3 + 4);
    uint32_t v = 0;
    int bits = 0;
    size_t n = 0;
    for (; data && *p && *p != '='; p++) {
        int d = *p >= 'A' && *p <= 'Z' ? *p - 'A' : *p >= 'a' && *p <= 'z' ? *p - 'a' + 26 : *p >= '0' && *p <= '9' ? *p - '0' + 52 : *p == '+' ? 62 : *p == '/' ? 63 : -1;
        if (d < 0) continue;
        v = v << 6 | (uint32_t)d;
        bits += 6;
        if (bits >= 8) data[n++] = (uint8_t)(v >> (bits -= 8));
    }
    *size = n;
    return data;
}

// Keeps a file or a picture in Downloads, beside what has its name there. Answers {"saved": its name}.
static bool save(Shell *s, const char *json) {
    char *src = field(json, "src"), *wanted = field(json, "name");
    char folder[PATH_BYTES], name[256], stem[200], path[PATH_BYTES + 512];
    size_t size = 0;
    const char *file = src ? local(src) : "";
    // A page's address with %20 in it is not a path: only what is written plainly is taken.
    uint8_t *data = *file ? whole(file, (size_t)1 << 30, &size) : src ? from_data(src, &size) : NULL;
    bool done = false;
    if (data && wanted && os_downloads(folder, sizeof folder)) {
        snprintf(name, sizeof name, "%s", *file ? named(file) : wanted);
        for (char *p = name; *p; p++)
            if (*p == '/' || *p == ':' || *p == '\\') *p = '-';
        char *first = name;
        while (*first == '.') first++;
        memmove(name, first, strlen(first) + 1);
        if (!*name) snprintf(name, sizeof name, "Untitled");
        char ending[40] = "";
        char *dot = strrchr(name, '.');
        if (dot && strlen(dot) < sizeof ending) {
            snprintf(ending, sizeof ending, "%s", dot);
            *dot = 0;
        } else if (!*file) {
            // A picture with no ending gets the one of its kind.
            snprintf(ending, sizeof ending, ".png");
            for (size_t i = 0; i < sizeof kinds / sizeof *kinds; i++)
                if (!strncmp(src + 5, kinds[i].type, strlen(kinds[i].type)) && src[5 + strlen(kinds[i].type)] == ';') {
                    snprintf(ending, sizeof ending, ".%s", kinds[i].ending);
                    break;
                }
        }
        snprintf(stem, sizeof stem, "%s", name);
        for (int i = 0; i < 1000 && !done; i++) {
            if (i) snprintf(name, sizeof name, "%s (%d)%s", stem, i, ending);
            else snprintf(name, sizeof name, "%s%s", stem, ending);
            snprintf(path, sizeof path, "%s/%s", folder, name);
            FILE *to = os_new(path);
            if (!to) {
                if (errno == EEXIST) continue;
                break;
            }
            done = fwrite(data, 1, size, to) == size;
            if (fclose(to)) done = false;
            if (!done) { os_remove(path); break; }
        }
    }
    if (done) {
        Text t = { 0 };
        say(&t, "{\"saved\":");
        say_string(&t, name, strlen(name));
        say(&t, "}");
        shell_gives(s->shell, SHELL_FILES_SAVE, (const uint8_t *)t.at, t.n);
        free(t.at);
    } else {
        fprintf(stderr, "intra: could not save into Downloads\n");
    }
    free(data);
    free(src);
    free(wanted);
    return done;
}

// An answer with where a file is now: {"at": its path}.
static void give_at(Shell *s, uint32_t what, const char *at) {
    Text t = { 0 };
    say(&t, "{\"at\":");
    say_string(&t, at, strlen(at));
    say(&t, "}");
    shell_gives(s->shell, what, (const uint8_t *)(t.lost ? "" : t.at), t.lost ? 0 : t.n);
    free(t.at);
}

static void sent(Shell *s, uint32_t what, Errand *errand) {
    void *more = realloc(s->errands, (s->errand_n + 1) * sizeof *s->errands);
    if (!more) {
        os_unrun(errand);
        shell_gives(s->shell, what, (const uint8_t *)"", 0);
        return;
    }
    s->errands = more;
    s->errands[s->errand_n].errand = errand;
    s->errands[s->errand_n++].what = what;
}

// The errands that are over, answered. An answer goes to who asked first (files.blood), so one waits for the earlier
// ones of its kind.
static void ran(Shell *s) {
    for (size_t i = 0; i < s->errand_n;) {
        size_t first = 0;
        while (s->errands[first].what != s->errands[i].what) first++;
        char at[PATH_BYTES];
        int how = first < i ? 0 : s->errands[i].errand ? os_ran(s->errands[i].errand, at, sizeof at) : 2;
        if (!how) {
            i++;
            continue;
        }
        uint32_t what = s->errands[i].what;
        memmove(s->errands + i, s->errands + i + 1, (--s->errand_n - i) * sizeof *s->errands);
        if (how == 1) give_at(s, what, at);
        else shell_gives(s->shell, what, (const uint8_t *)"", 0);
        tick(s);
    }
}

// A picture's bytes, a file to copy or a file to drag out, for the browser, which owns the clipboard and the pointer.
// False when it takes no such thing, or there is nothing of that name to hand it.
static bool hand_over(Shell *s, uint32_t kind, const char *json) {
    if (!(s->takes & kind)) return false;
    char *src = field(json, "src");
    const char *file = src ? local(src) : "";
    uint8_t *data = NULL;
    size_t n = 0;
    if (kind == HAND_PICTURE) {
        data = *file ? whole(file, MOST_PICTURE, &n) : src ? from_data(src, &n) : NULL;
    } else {
        FILE *there = *file ? os_read(file) : NULL;  // a file that is there and is one
        if (there) {
            fclose(there);
            n = strlen(file);
            data = (uint8_t *)strdup(file);
        }
    }
    free(src);
    struct Hand *more = data && n ? realloc(s->hands, (s->hand_n + 1) * sizeof *more) : NULL;
    if (!more) {
        free(data);
        return false;
    }
    s->hands = more;
    s->hands[s->hand_n++] = (struct Hand){ kind, data, n };
    return true;
}

// What a screen asked of the desktop. Paste goes to the host, which owns the clipboard; what nothing here can do yet is
// told it failed.
static void serve(Shell *s) {
    for (uint32_t what; (what = shell_wants(s->shell)) != SHELL_FILES_NONE;) {
        if (what == SHELL_FILES_PASTE) {
            s->paste = true;
            continue;
        }
        if (what >= SHELL_FILES_MINIMIZE && what <= SHELL_FILES_CLOSE) {
            s->window = what - SHELL_FILES_MINIMIZE + 1;
            continue;
        }
        if (what == SHELL_FILES_PICK || what == SHELL_FILES_SHOW) {
            size_t i = 0;
            while (i < sizeof s->choosing / sizeof *s->choosing && s->choosing[i].dialog) i++;
            Choice *dialog = i < sizeof s->choosing / sizeof *s->choosing ? os_choose(what == SHELL_FILES_PICK ? CHOOSE_FILES : CHOOSE_PAGE, s->parent) : NULL;
            if (dialog) {
                s->choosing[i].dialog = dialog;
                s->choosing[i].what = what;
            } else {
                shell_gives(s->shell, what, (const uint8_t *)"", 0);
            }
            continue;
        }
        uint8_t none;
        size_t n = shell_link(s->shell, &none, 0);  // one that was asked about a page or a file is taken with it
        char *took = n ? malloc(n + 1) : NULL;
        bool said = false;
        Errand *errand = NULL;
        if (took) {
            shell_link(s->shell, (uint8_t *)took, n);
            took[n] = '\0';
            // A page for the person's own browser: https alone, as on the Mac.
            if (what == SHELL_FILES_LINK && !strncmp(took, "https://", 8) && strlen(took) == n) errand = os_open(took);
            if (what == SHELL_FILES_SAVE) said = save(s, took);
            // The clipboard answers when the browser has (`gpui_shell_took`); a drag is under way once it is handed over.
            if (what == SHELL_FILES_COPY_PICTURE) said = hand_over(s, HAND_PICTURE, took);
            if (what == SHELL_FILES_COPY_FILE) said = hand_over(s, HAND_FILE, took);
            if (what == SHELL_FILES_CARRY && hand_over(s, HAND_DRAG, took)) {
                shell_gives(s->shell, what, (const uint8_t *)"{}", 2);
                said = true;
            }
            if (what == SHELL_FILES_FOLDER || what == SHELL_FILES_TRASH || what == SHELL_FILES_BACK) {
                char *src = field(took, "src"), *to = field(took, "to");
                if (src && what == SHELL_FILES_FOLDER) errand = os_show(src);
                if (src && what == SHELL_FILES_TRASH) errand = os_trash(local(src));
                if (src && to && what == SHELL_FILES_BACK && os_back(local(src), to)) {
                    give_at(s, what, to);
                    said = true;
                }
                free(src);
                free(to);
            }
        }
        free(took);
        // What has an errand, or could not get one, is answered in its turn; the rest can't be done here yet.
        if (what == SHELL_FILES_LINK || what == SHELL_FILES_FOLDER || what == SHELL_FILES_TRASH) sent(s, what, errand);
        else if (!said) shell_gives(s->shell, what, (const uint8_t *)"", 0);
    }
    ran(s);
    for (size_t i = 0; i < sizeof s->choosing / sizeof *s->choosing; i++) {
        char *paths = NULL;
        int how = s->choosing[i].dialog ? os_chosen(s->choosing[i].dialog, &paths) : 0;
        if (!how) continue;
        s->choosing[i].dialog = NULL;
        if (how == 1) chosen(s, s->choosing[i].what, paths);
        else shell_gives(s->shell, s->choosing[i].what, (const uint8_t *)"", 0);
        free(paths);
        tick(s);
    }
}

// ---- The pages that are not tabs' (kit/web.blood, kit/app.blood). The host stands a view of its own in each one's place, as
// mac/pages.m does; what each may do is the host's to hold. We say where they are, hand over what they load, and hear them.

static uint64_t rows_of(const Shell *s, uint32_t kind, double *out, size_t n) {
    return kind == KIND_WEB ? shell_webs(s->shell, out, n) : kind == KIND_SITE ? shell_sites(s->shell, out, n)
         : kind == KIND_APP ? shell_apps(s->shell, out, n) : 0;
}

// `SHELL_WEB_ROW` numbers for each page of `kind` the last draw wants (shell.h): how many.
uint64_t shell_embed_page_rows(Shell *s, uint32_t kind, double *out, uint64_t n) { return rows_of(s, kind, out, n); }

// What the page of `slot` loads: a chat's page, a site's address or an app's JSON. Its length; all of it when `cap` holds it.
uint64_t shell_embed_page_of(Shell *s, uint32_t kind, uint32_t slot, uint8_t *out, uint64_t cap) {
    return kind == KIND_WEB ? shell_web_page(s->shell, slot, out, cap) : kind == KIND_SITE ? shell_site_url(s->shell, slot, out, cap)
         : kind == KIND_APP ? shell_app_page(s->shell, slot, out, cap) : 0;
}

// A page of a chat can't reach a file: our faces go ahead of its source, and what draws diagrams into it (mac/webs.m).
static void add_face(Text *t, const char *family, const char *weight, const char *file) {
    char path[PATH_BYTES], name[64];
    snprintf(name, sizeof name, "fonts/%s", file);
    os_beside(path, sizeof path, name);
    size_t size = 0;
    uint8_t *data = whole(path, MOST_PICTURE, &size);
    if (!data) {
        fprintf(stderr, "intra: a face of ours is missing: %s\n", file);
        return;
    }
    char head[128];
    snprintf(head, sizeof head, "@font-face{font-family:'%s';font-weight:%s;src:url(data:font/ttf;base64,", family, weight);
    say(t, head);
    say_base64(t, data, size);
    say(t, ")}");
    free(data);
}

// Part 0 is the style with our faces, part 1 the library that draws diagrams. Its length; copied when `cap` holds it all.
uint64_t shell_embed_page_part(Shell *s, uint32_t part, uint8_t *out, uint64_t cap) {
    (void)s;
    static uint8_t *made[2];
    static size_t size[2];
    if (part > 1) return 0;
    if (!made[part] && part == 0) {
        Text t = { 0 };
        say(&t, "<style>");
        add_face(&t, "Host Grotesk", "100 900", "HostGrotesk.ttf");
        add_face(&t, "CommitMono", "400", "CommitMono-400.ttf");
        add_face(&t, "CommitMono", "500", "CommitMono-500.ttf");
        say(&t, "</style>");
        if (!t.lost) made[0] = (uint8_t *)t.at, size[0] = t.n;
        else free(t.at);
    } else if (!made[part]) {
        char path[PATH_BYTES];
        os_beside(path, sizeof path, "fonts/mermaid.js");
        made[1] = whole(path, MOST_PICTURE, &size[1]);
        if (!made[1]) fprintf(stderr, "intra: what draws diagrams is missing: %s\n", path);
    }
    if (!made[part]) return 0;
    if (cap >= size[part]) memcpy(out, made[part], size[part]);
    return size[part];
}

void shell_embed_web_says(Shell *s, uint32_t slot, double tall) { shell_web_says(s->shell, slot, tall); tick(s); }
void shell_embed_web_went(Shell *s, uint32_t slot, const uint8_t *url, uint64_t n) { shell_web_went(s->shell, slot, url, n); tick(s); }
void shell_embed_site_says(Shell *s, uint32_t slot, uint32_t what) { shell_site_says(s->shell, slot, what); tick(s); }
void shell_embed_site_went(Shell *s, uint32_t slot, const uint8_t *url, uint64_t n) { shell_site_went(s->shell, slot, url, n); tick(s); }
void shell_embed_app_is(Shell *s, uint32_t slot, uint32_t what) { shell_app_is(s->shell, slot, what); tick(s); }
uint64_t shell_embed_app_says(Shell *s, uint32_t slot, const uint8_t *json, uint64_t n, int32_t pressed) {
    bool used = shell_app_says(s->shell, slot, json, n, pressed != 0);
    tick(s);
    return used;
}
uint64_t shell_embed_app_word(Shell *s, uint32_t *slot, uint8_t *out, uint64_t cap) { return shell_app_word(s->shell, slot, out, cap); }

// How large the window is to be (mac/size.m), 0 by 0 when as the person has it.
void shell_embed_fits(Shell *s, double *out) { out[0] = s->fits_w, out[1] = s->fits_h; }

// Where those pages show, for the ground under ours: as `pages.m` cuts the glass.
static void find_holes(Shell *s) {
    s->holed = 0;
    for (uint32_t kind = 0; kind < KINDS; kind++) {
        double rows[SHELL_WEB_ROW * WEBS_MOST];
        uint64_t n = rows_of(s, kind, rows, sizeof rows / sizeof *rows);
        for (uint64_t i = 0; i < n; i++) {
            const double *r = rows + i * SHELL_WEB_ROW;
            float x = fmaxf(floorf((float)r[6]), 0), y = fmaxf(floorf((float)r[7]), 0);
            float x1 = fminf(ceilf((float)(r[6] + r[8])), (float)s->w), y1 = fminf(ceilf((float)(r[7] + r[9])), (float)s->h);
            if (!(r[8] > 0 && r[9] > 0 && x1 > x && y1 > y)) continue;
            // Only the page's own end is round, and only while it shows.
            bool end = y1 >= (float)(r[3] + r[5]) - 0.5f;
            s->holes[s->holed++] = (Hole){ x, y, x1 - x, y1 - y, end ? (float)r[10] : 0 };
        }
    }
}

// Takes what waits, draws, and tells the page's place when it moved. Call it after input, when `gpui_shell_bell` turns
// readable, and when `gpui_shell_wait` is over. Answers STEP_* bits.
uint64_t shell_embed_step(Shell *s) {
    double now = os_now();
    bool moving = !s->hidden && shell_moving(s->shell);
    if (moving || (s->due > 0 && now >= s->due)) tick(s);
    double wait = shell_step(s->shell, &s->look, SHELL_LOOK);
    serve(s);
    wait = shell_step(s->shell, &s->look, SHELL_LOOK);
    s->fits_w = s->look.fits_w;
    s->fits_h = s->look.fits_h;
    find_holes(s);
    ShellPage pages[SHELL_PAGES_MOST];
    set_places(s, pages, shell_web_pages(s->shell, pages, SHELL_PAGES_MOST * SHELL_PAGE_ROW));
    // An open dialog's answer wakes nothing of ours: it is looked for.
    for (size_t i = 0; i < sizeof s->choosing / sizeof *s->choosing; i++)
        if (s->choosing[i].dialog && (wait < 0 || wait > 0.1)) wait = 0.1;
    if (s->errand_n && (wait < 0 || wait > 0.05)) wait = 0.05;
    if (shell_present(s->shell) && !s->hidden) wait = 1.0 / 60;
    if (!s->hidden && shell_moving(s->shell) && (wait < 0 || wait > 1.0 / 60)) wait = 1.0 / 60;
    s->wait = wait;
    s->due = wait < 0 ? 0 : os_now() + wait;
    uint64_t bits = blood_ui_embed_frames(s->surface) != s->frames ? STEP_FRAME : 0;
    if (blood_ui_embed_copied(s->surface, NULL, 0)) bits |= STEP_COPIED;
    if (s->paste) bits |= STEP_PASTE;
    if (s->hand_n) bits |= STEP_HAND;
    if (s->window) bits |= STEP_MINIMIZE << (s->window - 1);
    s->window = 0;
    s->paste = false;
    return bits;
}

// Seconds until the next step that nothing outside asks for, -1 for none.
double shell_embed_wait(Shell *s) { return s->wait; }

// Turns readable when the hub has something for the window. -1 when the system gave none.
int32_t shell_embed_bell(Shell *s) { return shell_bell(s->shell); }

static float linear_to_srgb(float c) { return c <= 0.0031308f ? 12.92f * c : 1.055f * powf(c, 1 / 2.4f) - 0.055f; }

// What lies under ours where the Mac has its glass: an opaque ground in the frame's tone, round the pages' places, so that
// Chromium composites one layer. Ours is over it, premultiplied; inside a page's place ours stays as it is.
static void ground(const Shell *s, uint8_t *out, int w, int h) {
    float cover = fminf(fmaxf(s->look.tint[3], 0), 1);
    float base = s->look.dark > 0 ? 30 : 236;  // the desktop the Mac's light glass shows a trace of, as one grey
    uint8_t tone[3];
    for (int i = 0; i < 3; i++)
        tone[i] = (uint8_t)lroundf(linear_to_srgb(s->look.tint[2 - i]) * 255 * cover + base * (1 - cover));  // B, G, R
    float scale = (float)s->scale;
    for (int y = 0; y < h; y++) {
        float py = y + 0.5f;
        for (int x = 0; x < w; x++) {
            uint8_t *d = out + (size_t)(y * w + x) * 4;
            if (d[3] == 255) continue;  // nearly all of a frame: nothing shows under it
            float px = x + 0.5f, under = 1;
            for (size_t i = 0; i < s->shown; i++) {
                const Place *p = &s->places[i];
                float hx = p->x * scale, hy = p->y * scale, hw = p->shown * scale, hh = p->h * scale;
                if (!(px >= hx && py >= hy && px < hx + hw && py < hy + hh)) continue;
                float r = fminf(p->round * scale, fminf(hw, hh) / 2);
                float dx = fmaxf(fmaxf(hx + r - px, px - (hx + hw - r)), 0), dy = fmaxf(fmaxf(hy + r - py, py - (hy + hh - r)), 0);
                under = dx == 0 || dy == 0 ? 0 : fminf(fmaxf(sqrtf(dx * dx + dy * dy) - r + 0.5f, 0), 1);
                break;
            }
            for (size_t i = 0; i < s->holed && under > 0; i++) {
                const Hole *p = &s->holes[i];
                float hx = p->x * scale, hy = p->y * scale, hw = p->w * scale, hh = p->h * scale;
                if (!(px >= hx && py >= hy && px < hx + hw && py < hy + hh)) continue;
                float r = fminf(p->round * scale, fminf(hw, hh) / 2);
                float dx = fmaxf(fmaxf(hx + r - px, px - (hx + hw - r)), 0), dy = fmaxf(py - (hy + hh - r), 0);
                under = dx == 0 || dy == 0 ? 0 : fminf(fmaxf(sqrtf(dx * dx + dy * dy) - r + 0.5f, 0), 1);
                break;
            }
            if (under == 0) continue;
            unsigned a = d[3], rest = (unsigned)lroundf((255 - a) * under);
            if (!rest) continue;
            // The shaders' dither can leave a colour a step over its alpha: a byte that went past 255 would come out black.
            for (int i = 0; i < 3; i++) {
                unsigned v = d[i] + (tone[i] * rest + 127) / 255;
                d[i] = (uint8_t)(v < 255 ? v : 255);
            }
            d[3] = (uint8_t)(a + rest);
        }
    }
}

// The last frame into `out`, BGRA, premultiplied, `round(w*scale)` by `round(h*scale)`: its bytes, 0 when `out` is too
// small. Clear where the page shows.
uint64_t shell_embed_frame(Shell *s, uint8_t *out, uint64_t cap) {
    uint64_t n = blood_ui_read_pixels(s->surface, out, cap);
    if (!n) return 0;
    int w = (int)lroundf((float)s->w * (float)s->scale), h = (int)lroundf((float)s->h * (float)s->scale);
    if (n == (uint64_t)w * h * 4) ground(s, out, w, h);
    s->frames = blood_ui_embed_frames(s->surface);
    return n;
}

// The cursor to show over ours, a UI_CURSOR_*.
uint64_t shell_embed_cursor(Shell *s) { return blood_ui_embed_cursor(s->surface); }

// 0 when the point is the page's, 1 when it is ours, 2 where a bare press moves the window, 3 on our maximize button, which
// Windows shows its layouts at.
uint64_t shell_embed_at(Shell *s, float x, float y) { return shell_at(s->shell, x, y); }

// The slot of the page that has the window's keys (1: the browser's page), 0 when they are ours. Ask after every step
// and before every key.
uint64_t shell_embed_keys(Shell *s) { return shell_keys(s->shell); }

// The window's own chord, before the page and Chromium's menus: for a key held with Ctrl (mods bit 0) or Super (bit 3), and
// for F1 to F12. 1 when the window took it and did it. `key` and `mods` are as in EV_KEY.
uint64_t shell_embed_chord(Shell *s, int32_t key, uint32_t mods, int32_t repeat) {
    if (!(mods & 9 || (key >= 0xF704 && key <= 0xF70F)) || !shell_chord(s->shell, key, mods, repeat != 0, false)) return 0;
    shell_chord(s->shell, key, mods, repeat != 0, true);
    tick(s);
    return 1;
}

// A press went to the page at this point: it has the focus now. 1 when a step is due for it.
uint64_t shell_embed_page_pressed(Shell *s, float x, float y) { return shell_page_pressed(s->shell, x, y); }
// A key went to the page.
void shell_embed_page_typed(Shell *s) { shell_page_used(s->shell); }
// Tab went past the page's last field, or with `back` before its first. 1 when ours has the keys now.
uint64_t shell_embed_tab(Shell *s, int32_t back) { return shell_tab(s->shell, back != 0); }
// No button is down, and the release of a press never came. 1 when a step is due for it.
uint64_t shell_embed_let_go(Shell *s) { return shell_let_go(s->shell); }
// Whether Chromium's own page commands may run now.
uint64_t shell_embed_pages(Shell *s) { return shell_pages(s->shell); }

// The desktop went to dark mode, or left it.
void shell_embed_dusk(Shell *s, int32_t night) {
    shell_dusk(s->shell, night != 0);
    tick(s);
}

// Nobody can see the window, or it shows again.
void shell_embed_unseen(Shell *s, int32_t unseen) {
    s->hidden = unseen != 0;
    shell_unseen(s->shell, s->hidden);
    tick(s);
}

// A page fills the screen over all of ours, or no longer does.
void shell_embed_under(Shell *s, int32_t under) {
    shell_under(s->shell, under != 0);
    tick(s);
}

// The window went to full screen, or left it.
void shell_embed_full(Shell *s, int32_t full) {
    shell_full(s->shell, full != 0);
    tick(s);
}

// The window fills the desktop, or no longer does. The first call says that its buttons are ours to draw.
void shell_embed_large(Shell *s, int32_t large) {
    shell_ends(s->shell, large != 0);
    tick(s);
}

// How much of the page's right side the developer tools take, docked there.
void shell_embed_tools(Shell *s, float w) { shell_tools(s->shell, w); }

// What the browser calls this window (`Tab.window`), and whether it is a private one.
void shell_embed_called(Shell *s, const char *name, int32_t is_private) {
    if (name) shell_called(s->shell, (const uint8_t *)name, strlen(name), is_private != 0);
    tick(s);
}

// What was copied in ours, for the clipboard: its length (UTF-8), 0 when nothing waits. One that does not fit stays.
uint64_t shell_embed_copied(Shell *s, uint8_t *out, uint64_t cap) { return blood_ui_embed_copied(s->surface, out, cap); }

// What the browser does for us: HAND_* bits. Nothing is handed to one that says nothing.
void shell_embed_takes(Shell *s, uint64_t what) { s->takes = what; }

// The window as the desktop's dialogs name it, which keeps them in front of it.
void shell_embed_parent(Shell *s, const char *name) {
    if (name && strlen(name) < sizeof s->parent) snprintf(s->parent, sizeof s->parent, "%s", name);
}

// What waits for the browser, after a step said so (STEP_HAND): its length and, in `kind`, what it is (HAND_*). With room
// for it in `out` it is taken. 0 when nothing waits. A picture is the bytes of its file, a file and a drag its path.
uint64_t shell_embed_handed(Shell *s, uint32_t *kind, uint8_t *out, uint64_t cap) {
    if (!s->hand_n) return 0;
    struct Hand first = s->hands[0];
    *kind = first.kind;
    if (out && cap >= first.n) {
        memcpy(out, first.data, first.n);
        free(first.data);
        memmove(s->hands, s->hands + 1, --s->hand_n * sizeof *s->hands);
    }
    return first.n;
}

// Whether the clipboard has the picture or the file that was handed over.
void shell_embed_took(Shell *s, uint32_t kind, int32_t ok) {
    if (kind != HAND_PICTURE && kind != HAND_FILE) return;
    shell_gives(s->shell, kind == HAND_PICTURE ? SHELL_FILES_COPY_PICTURE : SHELL_FILES_COPY_FILE, (const uint8_t *)"{}", ok ? 2 : 0);
    tick(s);
}

// The clipboard's words, after a step asked for them (STEP_PASTE). Pictures and files are not taken yet.
void shell_embed_paste(Shell *s, const uint8_t *text, uint64_t len) {
    if (len > 10 * 1024 * 1024) return shell_gives(s->shell, SHELL_FILES_PASTE, (const uint8_t *)"", 0);
    Text t = { 0 };
    say(&t, "{\"files\":[],\"text\":");
    say_string(&t, (const char *)text, (size_t)len);
    say(&t, "}");
    if (!t.lost) shell_gives(s->shell, SHELL_FILES_PASTE, (const uint8_t *)t.at, t.n);
    free(t.at);
    tick(s);
}

// ---- The drive's lookups (mac/door.m), from C strings to door.blood's slices.

unsigned shell_door_rect(uint64_t shell, const char *key, float *out) {
    return shell_named(shell, (const uint8_t *)key, strlen(key), out, 4);
}

unsigned shell_door_find(uint64_t shell, const char *key, float *x, float *y) {
    float r[4];
    if (!shell_door_rect(shell, key, r)) return 0;
    *x = r[0] + r[2] / 2;
    *y = r[1] + r[3] / 2;
    return 1;
}

uint64_t shell_door_state(uint64_t shell, char *out, uint64_t cap) {
    if (!cap) return 0;
    uint64_t n = shell_said(shell, (uint8_t *)out, cap - 1);
    out[n] = 0;
    return n;
}

uint64_t shell_door_see(uint64_t shell, char *out, uint64_t cap) {
    uint8_t none;
    uint64_t n = shell_seen(shell, cap ? (uint8_t *)out : &none, cap ? cap - 1 : 0);
    if (cap) out[n < cap - 1 ? n : cap - 1] = 0;
    return n;
}
