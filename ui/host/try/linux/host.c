// The smallest program that stands where Chromium would: it owns the window, the events, the screen and the clipboard, draws
// a page of its own (a coloured box), and shows the window's library over it. It loads the library by path and knows only
// its names, and drives it the way ui/host/embed/README.md says Chromium does.
//
//   host <library> [--intra-root=<root>]     on Wayland when WAYLAND_DISPLAY is set, else on X11; SCALE=2 doubles
//
// With `--intra-root` it gives the window that root's hub, as the browser does. Lines on its input ask it things:
//   find <name>   where a thing of that name is, in points    see   the window in words, as JSON
//   night 0|1     the desktop's dark mode                    stats  what the frames so far took
//   called <name> what the browser calls this window         quit
#define _GNU_SOURCE
#include <dlfcn.h>
#include <poll.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>
#include <wayland-client.h>
#include <xcb/xcb.h>
#include <xkbcommon/xkbcommon.h>
#include <xkbcommon/xkbcommon-keysyms.h>
#include "xdg-shell-client-protocol.h"

// The words of ui/blood-ui/ui_host_abi.h that cross.
enum { EV_MOVE = 3, EV_DOWN = 4, EV_UP = 5, EV_SCROLL = 6, EV_KEY = 7, EV_TEXT = 8, EV_BLUR = 12, EV_FOCUS = 13 };
enum { MOD_CTRL = 1, MOD_SHIFT = 2, MOD_ALT = 4, MOD_SUPER = 8 };
enum { STEP_FRAME = 1, STEP_COPIED = 2, STEP_PASTE = 4 };

#define NAMES(X) \
    X(uint64_t, create, (uint64_t parent, uint64_t theme)) \
    X(void, set_event_callback, (uint64_t, uint64_t tell, uint64_t ctx)) \
    X(int32_t, set_hub, (uint64_t, const char *url, const char *token, const char *app)) \
    X(void, set_bounds, (uint64_t, int32_t part, double x, double y, double w, double h, double scale)) \
    X(void, input, (uint64_t, uint32_t kind, uint32_t mods, int32_t a, int32_t b)) \
    X(uint64_t, step, (uint64_t)) \
    X(double, wait, (uint64_t)) \
    X(int32_t, bell, (uint64_t)) \
    X(uint64_t, frame, (uint64_t, uint8_t *out, uint64_t cap)) \
    X(uint64_t, cursor, (uint64_t)) \
    X(uint64_t, at, (uint64_t, float x, float y)) \
    X(uint64_t, keys, (uint64_t)) \
    X(uint64_t, chord, (uint64_t, int32_t key, uint32_t mods, int32_t repeat)) \
    X(uint64_t, page_pressed, (uint64_t, float x, float y)) \
    X(void, page_typed, (uint64_t)) \
    X(void, dusk, (uint64_t, int32_t night)) \
    X(void, called, (uint64_t, const char *name, int32_t is_private)) \
    X(uint64_t, copied, (uint64_t, uint8_t *out, uint64_t cap)) \
    X(void, paste, (uint64_t, const uint8_t *text, uint64_t len)) \
    X(void, destroy, (uint64_t))
#define DECLARE(r, n, a) static r (*shell_##n) a;
NAMES(DECLARE)
static unsigned (*door_find)(uint64_t, const char *key, float *x, float *y);
static uint64_t (*door_see)(uint64_t, char *out, uint64_t cap);

static uint64_t shell;
static int width = 1100, height = 700, scale = 1;  // points, points, pixels for a point
static int page[4];                                // as the library last told
static uint8_t *ours, *screen;                     // BGRA, width*scale by height*scale
static char typed[64];                             // what the page was typed
static char clipboard[1 << 16];
static size_t clipped;
static int pressed_page;
static bool dirty, held_ours, running = true;
static uint64_t cursor_shown;
static double born;

enum { MOST_FRAMES = 4096 };
static struct { float step, read, show; } frames[MOST_FRAMES];
static unsigned frame_count, steps;

static double now_ms(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec * 1000.0 + t.tv_nsec / 1e6;
}

static void say(const char *what) { fprintf(stderr, "host: %s\n", what); }

static void tell(void *ctx, const char *json) {
    (void)ctx;
    fprintf(stderr, "host: the library says %s\n", json);
    // The first of the pages is the box; none: no box.
    int used, tab;
    if (sscanf(json, "{\"type\":\"pages\",\"used\":%d,\"pages\":[{\"tab\":\"%d\",\"x\":%d,\"y\":%d,\"w\":%d,\"h\":%d}", &used, &tab, &page[0], &page[1], &page[2], &page[3]) < 6) memset(page, 0, sizeof page);
    dirty = true;
}

// ---- Input, as Chromium is to hand it over.

// Whose a press is goes to whoever it is. A drag that began on ours is ours to its end.
static void button(double x, double y, int which, bool down, uint32_t mods) {
    bool of_page = down ? shell_at(shell, (float)x, (float)y) == 0 : !held_ours;
    if (of_page) {
        if (!down) return;
        pressed_page++;
        fprintf(stderr, "host: the page was pressed at %.0f,%.0f\n", x, y);
        shell_page_pressed(shell, (float)x, (float)y);
        dirty = true;
        return;
    }
    held_ours = down;
    shell_input(shell, down ? EV_DOWN : EV_UP, mods | (uint32_t)which << 16, (int32_t)(x * 16), (int32_t)(y * 16));
}

static void move(double x, double y, uint32_t mods) { shell_input(shell, EV_MOVE, mods, (int32_t)(x * 16), (int32_t)(y * 16)); }

// A notch of the wheel is 40 points, down when positive.
static void wheel(double notches) { shell_input(shell, EV_SCROLL, 0, 0, (int32_t)(-notches * 40 * 16)); }

static int32_t named(xkb_keysym_t sym) {
    switch (sym) {
    case XKB_KEY_Tab: case XKB_KEY_ISO_Left_Tab: return 9;
    case XKB_KEY_Return: case XKB_KEY_KP_Enter: return 13;
    case XKB_KEY_Escape: return 27;
    case XKB_KEY_space: return 32;
    case XKB_KEY_BackSpace: return 127;
    case XKB_KEY_Up: return 0xF700;
    case XKB_KEY_Down: return 0xF701;
    case XKB_KEY_Left: return 0xF702;
    case XKB_KEY_Right: return 0xF703;
    case XKB_KEY_Delete: return 0xF728;
    case XKB_KEY_Home: return 0xF729;
    case XKB_KEY_End: return 0xF72B;
    case XKB_KEY_Page_Up: return 0xF72C;
    case XKB_KEY_Page_Down: return 0xF72D;
    default: return sym >= XKB_KEY_F1 && sym <= XKB_KEY_F12 ? 0xF704 + (int32_t)(sym - XKB_KEY_F1) : 0;
    }
}

// `plain` is the key without Shift, `sym` with what is held. The window's chords first, then whoever has the keys.
static void key(xkb_keysym_t sym, xkb_keysym_t plain, uint32_t mods) {
    if (plain >= XKB_KEY_Shift_L && plain <= XKB_KEY_Hyper_R) return;
    int32_t code = named(plain);
    uint32_t ch = xkb_keysym_to_utf32(mods & (MOD_CTRL | MOD_SUPER) ? plain : sym);
    int32_t chord = code ? code : (int32_t)ch;
    if (chord && (mods & (MOD_CTRL | MOD_SUPER) || chord >= 0xF704) && shell_chord(shell, chord, mods, 0)) return;
    if (shell_keys(shell)) {
        size_t n = strlen(typed);
        if (!(mods & (MOD_CTRL | MOD_SUPER)) && ch >= 32 && ch < 127 && n + 1 < sizeof typed) typed[n] = (char)ch;
        fprintf(stderr, "host: the page has typed \"%s\"\n", typed);
        shell_page_typed(shell);
        dirty = true;
    } else if (code && !(code == 32 && !(mods & (MOD_CTRL | MOD_SUPER)))) {
        shell_input(shell, EV_KEY, mods, code, 0);
    } else if (mods & (MOD_CTRL | MOD_SUPER)) {
        if (ch) shell_input(shell, EV_KEY, mods, (int32_t)ch, 0);
    } else if (ch >= 32 && ch != 127) {
        shell_input(shell, EV_TEXT, mods, 0, (int32_t)ch);
    }
}

static void resize(int w, int h) {
    if (w < 1 || h < 1 || (w == width && h == height && screen)) return;
    width = w;
    height = h;
    size_t bytes = (size_t)width * scale * height * scale * 4;
    ours = realloc(ours, bytes);
    screen = realloc(screen, bytes);
    memset(ours, 0, bytes);
    shell_set_bounds(shell, 0, 0, 0, width, height, scale);
    dirty = true;
}

// ---- The screen: black, the page as a box with a stripe for each press and a mark for each letter, then ours over both.

static void compose(void) {
    int w = width * scale, h = height * scale;
    for (int y = 0; y < h; y++) {
        for (int x = 0; x < w; x++) {
            uint8_t *d = screen + (size_t)(y * w + x) * 4;
            int px = x / scale - page[0], py = y / scale - page[1];
            uint8_t b = 0, g = 0, r = 0;
            if (px >= 0 && py >= 0 && px < page[2] && py < page[3]) {
                b = 190, g = 120, r = 30;  // the page: blue
                if (py >= 20 && py < 60 && px >= 20 && (px - 20) % 30 < 20 && (px - 20) / 30 < pressed_page) b = 0, g = 220, r = 255;
                if (py >= 80 && py < 100 && px >= 20 && (px - 20) % 14 < 10 && (px - 20) / 14 < (int)strlen(typed)) b = 255, g = 255, r = 255;
            }
            const uint8_t *s = ours + (size_t)(y * w + x) * 4;
            const uint8_t under[3] = { b, g, r };
            for (int i = 0; i < 3; i++) {
                int v = s[i] + under[i] * (255 - s[3]) / 255;
                d[i] = (uint8_t)(v < 255 ? v : 255);
            }
            d[3] = 255;
        }
    }
}

// One turn: the library takes its step, and what changed is put together. Answers whether to show it.
static bool turn(void) {
    double a = now_ms();
    uint64_t bits = shell_step(shell);
    double b = now_ms();
    steps++;
    if (bits & STEP_COPIED) {
        uint64_t n = shell_copied(shell, (uint8_t *)clipboard, sizeof clipboard - 1);
        if (n && n < sizeof clipboard) {
            clipped = n;
            fprintf(stderr, "host: copied \"%.*s\"\n", (int)n, clipboard);
        }
    }
    if (bits & STEP_PASTE) {
        fprintf(stderr, "host: pasting %zu bytes\n", clipped);
        shell_paste(shell, (const uint8_t *)clipboard, clipped);
    }
    uint64_t cursor = shell_cursor(shell);
    if (cursor != cursor_shown) fprintf(stderr, "host: cursor %llu\n", (unsigned long long)(cursor_shown = cursor));
    bool frame = (bits & STEP_FRAME) && shell_frame(shell, ours, (uint64_t)width * scale * height * scale * 4) != 0;
    double c = now_ms();
    if (frame) dirty = true;
    if (!dirty) return false;
    compose();
    if (frame) {
        static bool first = true;
        if (first) fprintf(stderr, "host: first frame %.0f ms after the library was asked to open\n", now_ms() - born);
        first = false;
        if (frame_count < MOST_FRAMES) {
            frames[frame_count].step = (float)(b - a);
            frames[frame_count].read = (float)(c - b);
            frames[frame_count].show = (float)(now_ms() - c);
            frame_count++;
        }
    }
    dirty = false;
    return true;
}

// How long to sleep: until something happens, or the library's next step.
static int timeout(void) {
    double wait = shell_wait(shell);
    if (wait < 0) return -1;
    return wait > 60 ? 60000 : (int)(wait * 1000 + 0.999);
}

static int by_float(const void *a, const void *b) { return (*(const float *)a > *(const float *)b) - (*(const float *)a < *(const float *)b); }

static void stats(void) {
    static float all[MOST_FRAMES];
    printf("frames %u, steps %u, %dx%d px", frame_count, steps, width * scale, height * scale);
    static const char *const what[] = { "step", "read", "show", "all" };
    for (int k = 0; k < 4 && frame_count; k++) {
        for (unsigned i = 0; i < frame_count; i++)
            all[i] = k == 0 ? frames[i].step : k == 1 ? frames[i].read : k == 2 ? frames[i].show : frames[i].step + frames[i].read + frames[i].show;
        qsort(all, frame_count, sizeof *all, by_float);
        printf(", %s p50 %.1f p95 %.1f max %.1f", what[k], all[frame_count / 2], all[frame_count * 95 / 100], all[frame_count - 1]);
    }
    printf("\n");
    frame_count = steps = 0;
}

static void asked(char *line) {
    line[strcspn(line, "\n")] = 0;
    float x, y;
    if (!strncmp(line, "find ", 5)) {
        if (door_find(shell, line + 5, &x, &y)) printf("at %.0f %.0f\n", x, y);
        else printf("nowhere\n");
    } else if (!strcmp(line, "see")) {
        static char words[1 << 20];
        door_see(shell, words, sizeof words);
        printf("%s\n", words);
    } else if (!strncmp(line, "called ", 7)) {
        shell_called(shell, line + 7, 0);
    } else if (!strncmp(line, "night ", 6)) {
        shell_dusk(shell, atoi(line + 6));
    } else if (!strcmp(line, "stats")) {
        stats();
    } else if (!strcmp(line, "quit")) {
        running = false;
    }
    fflush(stdout);
}

static void asks(void) {
    static char line[512];
    static size_t n;
    static bool closed;
    if (closed) return;
    char c;
    ssize_t got = read(0, &c, 1);
    if (got <= 0) { closed = true; return; }
    if (c != '\n') { if (n + 1 < sizeof line) line[n++] = c; return; }
    line[n] = 0;
    n = 0;
    asked(line);
}

// The display, the hub's bell and our own input, until one of them has something or the library's time is up.
static short sleeps(int display, int ms) {
    static bool deaf;
    struct pollfd p[3] = { { .fd = display, .events = POLLIN }, { .fd = shell_bell(shell), .events = POLLIN }, { .fd = deaf ? -1 : 0, .events = POLLIN } };
    poll(p, 3, ms);
    if (p[2].revents & POLLIN) asks();
    else if (p[2].revents) deaf = true;
    return p[0].revents;
}

// ---- X11

static uint32_t x_mods(uint16_t state) {
    return (state & XCB_MOD_MASK_CONTROL ? MOD_CTRL : 0) | (state & XCB_MOD_MASK_SHIFT ? MOD_SHIFT : 0) |
           (state & XCB_MOD_MASK_1 ? MOD_ALT : 0) | (state & XCB_MOD_MASK_4 ? MOD_SUPER : 0);
}

static void x11(void) {
    xcb_connection_t *c = xcb_connect(NULL, NULL);
    if (xcb_connection_has_error(c)) { say("no X display"); exit(1); }
    xcb_screen_t *scr = xcb_setup_roots_iterator(xcb_get_setup(c)).data;
    xcb_window_t win = xcb_generate_id(c);
    uint32_t mask[] = { scr->black_pixel,
        XCB_EVENT_MASK_EXPOSURE | XCB_EVENT_MASK_STRUCTURE_NOTIFY | XCB_EVENT_MASK_BUTTON_PRESS | XCB_EVENT_MASK_BUTTON_RELEASE |
        XCB_EVENT_MASK_POINTER_MOTION | XCB_EVENT_MASK_KEY_PRESS | XCB_EVENT_MASK_FOCUS_CHANGE };
    xcb_create_window(c, XCB_COPY_FROM_PARENT, win, scr->root, 0, 0, width * scale, height * scale, 0, XCB_WINDOW_CLASS_INPUT_OUTPUT,
                      scr->root_visual, XCB_CW_BACK_PIXEL | XCB_CW_EVENT_MASK, mask);
    xcb_change_property(c, XCB_PROP_MODE_REPLACE, win, XCB_ATOM_WM_NAME, XCB_ATOM_STRING, 8, 4, "Host");
    xcb_gcontext_t gc = xcb_generate_id(c);
    xcb_create_gc(c, gc, win, 0, NULL);
    xcb_map_window(c, win);
    xcb_set_input_focus(c, XCB_INPUT_FOCUS_PARENT, win, XCB_CURRENT_TIME);
    resize(width, height);
    shell_input(shell, EV_FOCUS, 0, 0, 0);
    xcb_flush(c);
    const xcb_setup_t *setup = xcb_get_setup(c);
    xcb_get_keyboard_mapping_reply_t *map = NULL;
    while (running) {
        xcb_generic_event_t *e;
        while ((e = xcb_poll_for_event(c))) {
            switch (e->response_type & 0x7f) {
            case XCB_EXPOSE: dirty = true; break;
            case XCB_FOCUS_IN: shell_input(shell, EV_FOCUS, 0, 0, 0); break;
            case XCB_FOCUS_OUT: shell_input(shell, EV_BLUR, 0, 0, 0); break;
            case XCB_MAPPING_NOTIFY: free(map); map = NULL; break;
            case XCB_CONFIGURE_NOTIFY: {
                xcb_configure_notify_event_t *n = (void *)e;
                resize(n->width / scale, n->height / scale);
                break;
            }
            case XCB_MOTION_NOTIFY: {
                xcb_motion_notify_event_t *m = (void *)e;
                move((double)m->event_x / scale, (double)m->event_y / scale, x_mods(m->state));
                break;
            }
            case XCB_BUTTON_PRESS: case XCB_BUTTON_RELEASE: {
                xcb_button_press_event_t *b = (void *)e;
                bool down = (e->response_type & 0x7f) == XCB_BUTTON_PRESS;
                double x = (double)b->event_x / scale, y = (double)b->event_y / scale;
                if (b->detail <= 3) button(x, y, b->detail == 1 ? 0 : b->detail == 3 ? 1 : 2, down, x_mods(b->state));
                else if (down && (b->detail == 4 || b->detail == 5) && shell_at(shell, (float)x, (float)y)) wheel(b->detail == 5 ? 1 : -1);
                break;
            }
            case XCB_KEY_PRESS: {
                xcb_key_press_event_t *k = (void *)e;
                // Asked at the first key, and again when the keys are laid out anew, as xdotool does to type.
                if (!map) map = xcb_get_keyboard_mapping_reply(
                    c, xcb_get_keyboard_mapping(c, setup->min_keycode, setup->max_keycode - setup->min_keycode + 1), NULL);
                if (!map) break;
                xcb_keysym_t *row = xcb_get_keyboard_mapping_keysyms(map) + (k->detail - setup->min_keycode) * map->keysyms_per_keycode;
                xkb_keysym_t plain = row[0], with = k->state & XCB_MOD_MASK_SHIFT ? (row[1] ? row[1] : xkb_keysym_to_upper(row[0])) : row[0];
                key(with, xkb_keysym_to_lower(plain), x_mods(k->state));
                break;
            }
            }
            free(e);
        }
        if (xcb_connection_has_error(c)) break;
        if (turn()) {
            // In strips: one request holds no more than the server takes.
            int w = width * scale, h = height * scale, rows = 64;
            for (int y = 0; y < h; y += rows) {
                int n = h - y < rows ? h - y : rows;
                xcb_put_image(c, XCB_IMAGE_FORMAT_Z_PIXMAP, win, gc, w, n, 0, y, 0, scr->root_depth, (uint32_t)(w * n * 4), screen + (size_t)y * w * 4);
            }
        }
        xcb_flush(c);
        sleeps(xcb_get_file_descriptor(c), timeout());
    }
    free(map);
    xcb_disconnect(c);
}

// ---- Wayland

static struct wl_compositor *compositor;
static struct wl_shm *shm;
static struct wl_seat *seat;
static struct xdg_wm_base *base;
static struct wl_surface *surface;
static struct xkb_context *xkb;
static struct xkb_keymap *keymap;
static struct xkb_state *keys;
static double px, py;
static int want_w, want_h;
static bool configured;

static uint32_t wl_mods(void) {
    if (!keys) return 0;
    #define HELD(n) (xkb_state_mod_name_is_active(keys, n, XKB_STATE_MODS_EFFECTIVE) > 0)
    return (HELD(XKB_MOD_NAME_CTRL) ? MOD_CTRL : 0) | (HELD(XKB_MOD_NAME_SHIFT) ? MOD_SHIFT : 0) |
           (HELD(XKB_MOD_NAME_ALT) ? MOD_ALT : 0) | (HELD(XKB_MOD_NAME_LOGO) ? MOD_SUPER : 0);
}

static void ping(void *d, struct xdg_wm_base *b, uint32_t serial) { (void)d; xdg_wm_base_pong(b, serial); }
static const struct xdg_wm_base_listener base_l = { ping };

static void p_enter(void *d, struct wl_pointer *p, uint32_t s, struct wl_surface *sf, wl_fixed_t x, wl_fixed_t y) { (void)d; (void)p; (void)s; (void)sf; px = wl_fixed_to_double(x); py = wl_fixed_to_double(y); }
static void p_leave(void *d, struct wl_pointer *p, uint32_t s, struct wl_surface *sf) { (void)d; (void)p; (void)s; (void)sf; move(-1, -1, 0); }
static void p_motion(void *d, struct wl_pointer *p, uint32_t t, wl_fixed_t x, wl_fixed_t y) { (void)d; (void)p; (void)t; px = wl_fixed_to_double(x); py = wl_fixed_to_double(y); move(px, py, wl_mods()); }
static void p_button(void *d, struct wl_pointer *p, uint32_t s, uint32_t t, uint32_t code, uint32_t state) {
    (void)d; (void)p; (void)s; (void)t;
    // BTN_LEFT, BTN_RIGHT, BTN_MIDDLE of linux/input-event-codes.h.
    if (code >= 0x110 && code <= 0x112) button(px, py, (int)(code - 0x110), state == WL_POINTER_BUTTON_STATE_PRESSED, wl_mods());
}
static void p_axis(void *d, struct wl_pointer *p, uint32_t t, uint32_t axis, wl_fixed_t v) {
    (void)d; (void)p; (void)t;
    if (axis == 0 && shell_at(shell, (float)px, (float)py)) wheel(wl_fixed_to_double(v) / 15);
}
static const struct wl_pointer_listener pointer_l = { .enter = p_enter, .leave = p_leave, .motion = p_motion, .button = p_button, .axis = p_axis };

static void k_keymap(void *d, struct wl_keyboard *k, uint32_t format, int32_t fd, uint32_t size) {
    (void)d; (void)k; (void)format;
    char *text = mmap(NULL, size, PROT_READ, MAP_PRIVATE, fd, 0);
    if (text != MAP_FAILED) {
        if (keys) xkb_state_unref(keys);
        if (keymap) xkb_keymap_unref(keymap);
        keymap = xkb_keymap_new_from_buffer(xkb, text, strnlen(text, size), XKB_KEYMAP_FORMAT_TEXT_V1, XKB_KEYMAP_COMPILE_NO_FLAGS);
        keys = keymap ? xkb_state_new(keymap) : NULL;
        munmap(text, size);
    }
    close(fd);
}
static void k_enter(void *d, struct wl_keyboard *k, uint32_t s, struct wl_surface *sf, struct wl_array *a) { (void)d; (void)k; (void)s; (void)sf; (void)a; shell_input(shell, EV_FOCUS, 0, 0, 0); }
static void k_leave(void *d, struct wl_keyboard *k, uint32_t s, struct wl_surface *sf) { (void)d; (void)k; (void)s; (void)sf; shell_input(shell, EV_BLUR, 0, 0, 0); }
static void k_key(void *d, struct wl_keyboard *k, uint32_t s, uint32_t t, uint32_t code, uint32_t state) {
    (void)d; (void)k; (void)s; (void)t;
    if (!keys || state != WL_KEYBOARD_KEY_STATE_PRESSED) return;
    const xkb_keysym_t *plain;
    xkb_layout_index_t layout = xkb_state_key_get_layout(keys, code + 8);
    if (xkb_keymap_key_get_syms_by_level(keymap, code + 8, layout, 0, &plain) < 1) return;
    key(xkb_state_key_get_one_sym(keys, code + 8), plain[0], wl_mods());
}
static void k_mods(void *d, struct wl_keyboard *k, uint32_t s, uint32_t a, uint32_t b, uint32_t c, uint32_t g) { (void)d; (void)k; (void)s; if (keys) xkb_state_update_mask(keys, a, b, c, 0, 0, g); }
static const struct wl_keyboard_listener keyboard_l = { .keymap = k_keymap, .enter = k_enter, .leave = k_leave, .key = k_key, .modifiers = k_mods };

static void capabilities(void *d, struct wl_seat *s, uint32_t caps) {
    static struct wl_pointer *p;
    static struct wl_keyboard *k;
    (void)d;
    if ((caps & WL_SEAT_CAPABILITY_POINTER) && !p) wl_pointer_add_listener(p = wl_seat_get_pointer(s), &pointer_l, NULL);
    if ((caps & WL_SEAT_CAPABILITY_KEYBOARD) && !k) wl_keyboard_add_listener(k = wl_seat_get_keyboard(s), &keyboard_l, NULL);
    // A keyboard that goes, as one a tool made, leaves ours dead: the next is asked for anew.
    if (!(caps & WL_SEAT_CAPABILITY_KEYBOARD) && k) { wl_keyboard_destroy(k); k = NULL; }
}
static const struct wl_seat_listener seat_l = { .capabilities = capabilities };

static void global(void *d, struct wl_registry *r, uint32_t name, const char *i, uint32_t v) {
    (void)d; (void)v;
    if (!strcmp(i, wl_compositor_interface.name)) compositor = wl_registry_bind(r, name, &wl_compositor_interface, 4);
    else if (!strcmp(i, wl_shm_interface.name)) shm = wl_registry_bind(r, name, &wl_shm_interface, 1);
    else if (!strcmp(i, wl_seat_interface.name)) wl_seat_add_listener(seat = wl_registry_bind(r, name, &wl_seat_interface, 1), &seat_l, NULL);
    else if (!strcmp(i, xdg_wm_base_interface.name)) xdg_wm_base_add_listener(base = wl_registry_bind(r, name, &xdg_wm_base_interface, 1), &base_l, NULL);
}
static void gone(void *d, struct wl_registry *r, uint32_t n) { (void)d; (void)r; (void)n; }
static const struct wl_registry_listener registry_l = { global, gone };

static void s_configure(void *d, struct xdg_surface *s, uint32_t serial) { (void)d; xdg_surface_ack_configure(s, serial); configured = true; dirty = true; }
static const struct xdg_surface_listener surface_l = { s_configure };
static void t_configure(void *d, struct xdg_toplevel *t, int32_t w, int32_t h, struct wl_array *a) { (void)d; (void)t; (void)a; want_w = w; want_h = h; }
static void t_close(void *d, struct xdg_toplevel *t) { (void)d; (void)t; running = false; }
static const struct xdg_toplevel_listener top_l = { .configure = t_configure, .close = t_close };

static void released(void *d, struct wl_buffer *b) { (void)d; wl_buffer_destroy(b); }
static const struct wl_buffer_listener buffer_l = { released };

static void show(void) {
    int w = width * scale, h = height * scale, bytes = w * h * 4;
    int fd = memfd_create("host", MFD_CLOEXEC);
    if (fd < 0 || ftruncate(fd, bytes) != 0) { say("no shared memory"); exit(1); }
    void *at = mmap(NULL, bytes, PROT_WRITE, MAP_SHARED, fd, 0);
    memcpy(at, screen, bytes);
    munmap(at, bytes);
    struct wl_shm_pool *pool = wl_shm_create_pool(shm, fd, bytes);
    struct wl_buffer *buffer = wl_shm_pool_create_buffer(pool, 0, w, h, w * 4, WL_SHM_FORMAT_XRGB8888);
    wl_shm_pool_destroy(pool);
    close(fd);
    wl_buffer_add_listener(buffer, &buffer_l, NULL);
    wl_surface_set_buffer_scale(surface, scale);
    wl_surface_attach(surface, buffer, 0, 0);
    wl_surface_damage(surface, 0, 0, width, height);
    wl_surface_commit(surface);
}

static void wayland(void) {
    struct wl_display *display = wl_display_connect(NULL);
    if (!display) { say("no Wayland display"); exit(1); }
    xkb = xkb_context_new(XKB_CONTEXT_NO_FLAGS);
    wl_registry_add_listener(wl_display_get_registry(display), &registry_l, NULL);
    wl_display_roundtrip(display);
    surface = wl_compositor_create_surface(compositor);
    struct xdg_surface *xs = xdg_wm_base_get_xdg_surface(base, surface);
    xdg_surface_add_listener(xs, &surface_l, NULL);
    struct xdg_toplevel *top = xdg_surface_get_toplevel(xs);
    xdg_toplevel_add_listener(top, &top_l, NULL);
    xdg_toplevel_set_title(top, "Host");
    wl_surface_commit(surface);
    while (!configured && wl_display_dispatch(display) >= 0) {}
    resize(want_w ? want_w : width, want_h ? want_h : height);
    while (running) {
        wl_display_dispatch_pending(display);
        if (want_w && want_h) resize(want_w, want_h);
        if (turn()) show();
        while (wl_display_prepare_read(display) != 0) wl_display_dispatch_pending(display);
        wl_display_flush(display);
        if (sleeps(wl_display_get_fd(display), timeout()) & POLLIN) wl_display_read_events(display);
        else wl_display_cancel_read(display);
        if (wl_display_get_error(display)) break;
    }
}

// The hub's address and the person's token, as <root>/hub has them. Neither is printed.
static bool hub_of(const char *root, char *url, char *token, size_t cap) {
    char path[4096], text[4096] = "";
    snprintf(path, sizeof path, "%s/hub", root);
    FILE *f = fopen(path, "re");
    if (!f) return false;
    size_t n = fread(text, 1, sizeof text - 1, f);
    fclose(f);
    text[n] = 0;
    static const char *const fields[] = { "\"url\"", "\"token\"" };
    char *out[] = { url, token };
    for (int i = 0; i < 2; i++) {
        char *p = strstr(text, fields[i]);
        if (!p || !(p = strchr(p + strlen(fields[i]), '"'))) return false;
        size_t len = strcspn(p + 1, "\"");
        if (len >= cap) return false;
        memcpy(out[i], p + 1, len);
        out[i][len] = 0;
    }
    return true;
}

int main(int argc, char **argv) {
    if (argc < 2) return fprintf(stderr, "host <library> [--intra-root=<root>]\n"), 2;
    if (getenv("SCALE")) scale = atoi(getenv("SCALE")) == 2 ? 2 : 1;
    void *lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
    if (!lib) return fprintf(stderr, "host: %s\n", dlerror()), 1;
    // Chromium looks each name up and calls what it finds: one that is missing stops here.
    #define LOOK(r, n, a) *(void **)&shell_##n = dlsym(lib, "gpui_shell_" #n); \
        if (!shell_##n) return fprintf(stderr, "host: the library has no gpui_shell_%s\n", #n), 1;
    NAMES(LOOK)
    *(void **)&door_find = dlsym(lib, "rs_find");
    *(void **)&door_see = dlsym(lib, "rs_see");
    if (!door_find || !door_see) return say("the library has no drive's names"), 1;
    born = now_ms();
    shell = shell_create(0, 0);
    if (!shell) return say("the library opened no window"), 1;
    shell_set_event_callback(shell, (uint64_t)(uintptr_t)tell, 0);
    for (int i = 2; i < argc; i++) {
        char url[256], token[256];
        if (strncmp(argv[i], "--intra-root=", 13)) continue;
        if (!hub_of(argv[i] + 13, url, token, sizeof url)) return say("that root has no hub"), 1;
        if (shell_set_hub(shell, url, token, "") != 0) return say("the library refused the hub"), 1;
    }
    if (getenv("WAYLAND_DISPLAY")) wayland();
    else x11();
    shell_destroy(shell);
    return 0;
}
