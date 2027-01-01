// The Linux half of the hub's one folder watch (watch.blood): inotify for the folder, an eventfd for the end.
#define _GNU_SOURCE
#include <poll.h>
#include <stdint.h>
#include <sys/eventfd.h>
#include <sys/inotify.h>
#include <unistd.h>

/// `both[0]` hears of `folder` (none when it is empty), `both[1]` of the end. 0, or -1 with neither open.
int intra_watch_open(const char *folder, int32_t *both) {
    int names = inotify_init1(IN_NONBLOCK | IN_CLOEXEC);
    int end = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
    if (names >= 0 && end >= 0 &&
        (!folder[0] || inotify_add_watch(names, folder, IN_CREATE | IN_DELETE | IN_MOVED_FROM | IN_MOVED_TO | IN_ONLYDIR) >= 0)) {
        both[0] = names;
        both[1] = end;
        return 0;
    }
    if (names >= 0) close(names);
    if (end >= 0) close(end);
    return -1;
}

/// Waits until a name came, went or changed since the last wait, or the end was told, `limit_ms` at most (-1: none).
void intra_watch_rest(int names, int end, int limit_ms) {
    struct pollfd both[2] = {{.fd = names, .events = POLLIN}, {.fd = end, .events = POLLIN}};
    if (poll(both, 2, limit_ms) <= 0) return;
    char heard[4096];
    while (read(names, heard, sizeof heard) > 0) {}
}

/// Told once, and it stays told: nobody reads it.
void intra_watch_end(int end) {
    uint64_t one = 1;
    ssize_t told = write(end, &one, sizeof one);
    (void)told;
}
