// pointer: a mouse for a headless wlroots compositor (Sway), which has none of its own. It stays connected, so the seat
// has a pointer while it runs, and does what each line of its input says:
//   move <x> <y> <width> <height>   to a point of an output that large
//   press <n> | release <n>         1 left, 2 middle, 3 right
//   wheel <notches>                 down when positive
//
//   wayland-scanner client-header pointer.xml pointer.h && wayland-scanner private-code pointer.xml pointer-code.c
//   clang -o pointer pointer.c pointer-code.c -lwayland-client
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <wayland-client.h>
#include "pointer.h"

static struct zwlr_virtual_pointer_manager_v1 *manager;
static struct wl_seat *seat;

static void global(void *data, struct wl_registry *registry, uint32_t name, const char *interface, uint32_t version) {
    (void)data; (void)version;
    if (!strcmp(interface, zwlr_virtual_pointer_manager_v1_interface.name)) manager = wl_registry_bind(registry, name, &zwlr_virtual_pointer_manager_v1_interface, 1);
    if (!strcmp(interface, wl_seat_interface.name)) seat = wl_registry_bind(registry, name, &wl_seat_interface, 1);
}
static void gone(void *data, struct wl_registry *registry, uint32_t name) { (void)data; (void)registry; (void)name; }
static const struct wl_registry_listener listener = { global, gone };

int main(void) {
    struct wl_display *display = wl_display_connect(NULL);
    if (!display) return fprintf(stderr, "pointer: no Wayland display\n"), 1;
    struct wl_registry *registry = wl_display_get_registry(display);
    wl_registry_add_listener(registry, &listener, NULL);
    wl_display_roundtrip(display);
    if (!manager || !seat) return fprintf(stderr, "pointer: this compositor takes no virtual pointer\n"), 1;
    struct zwlr_virtual_pointer_v1 *p = zwlr_virtual_pointer_manager_v1_create_virtual_pointer(manager, seat);
    wl_display_roundtrip(display);
    char line[128];
    uint32_t time = 0;
    while (fgets(line, sizeof line, stdin)) {
        unsigned x, y, w, h, n;
        int notches;
        time += 10;
        if (sscanf(line, "move %u %u %u %u", &x, &y, &w, &h) == 4) {
            zwlr_virtual_pointer_v1_motion_absolute(p, time, x, y, w, h);
        } else if (sscanf(line, "press %u", &n) == 1 || sscanf(line, "release %u", &n) == 1) {
            // BTN_LEFT, BTN_MIDDLE, BTN_RIGHT of linux/input-event-codes.h.
            uint32_t button = n == 1 ? 0x110u : n == 2 ? 0x112u : 0x111u;
            zwlr_virtual_pointer_v1_button(p, time, button, line[0] == 'p');
        } else if (sscanf(line, "wheel %d", &notches) == 1) {
            zwlr_virtual_pointer_v1_axis_source(p, WL_POINTER_AXIS_SOURCE_WHEEL);
            zwlr_virtual_pointer_v1_axis_discrete(p, time, WL_POINTER_AXIS_VERTICAL_SCROLL, wl_fixed_from_int(15 * notches), notches);
        } else {
            fprintf(stderr, "pointer: not understood: %s", line);
            continue;
        }
        zwlr_virtual_pointer_v1_frame(p);
        wl_display_roundtrip(display);
    }
    wl_display_disconnect(display);
    return 0;
}
