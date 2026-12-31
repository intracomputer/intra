// The Windows half of `deliver`. No version is delivered there yet, so nothing is cloned or linked (a symlink takes a right
// a person does not have), and the watch has only the hub's end to tell of.
#include <errno.h>
#include <stdint.h>
#include <windows.h>

static int refused(void) {
    errno = ENOSYS;
    return -1;
}

int clonefile(const char *from, const char *to, uint32_t flags) {
    (void)from, (void)to, (void)flags;
    return refused();
}
int link(const char *from, const char *to) {
    (void)from, (void)to;
    return refused();
}
int symlink(const char *target, const char *at) {
    (void)target, (void)at;
    return refused();
}

/// `both[1]` is the event of the end; there is no folder's. 0, or -1.
int intra_watch_open(const char *folder, int32_t *both) {
    (void)folder;
    // Told once, and it stays told. A handle's value fits in 32 bits.
    HANDLE end = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (!end) return -1;
    both[0] = -1;
    both[1] = (int32_t)(intptr_t)end;
    return 0;
}

void intra_watch_rest(int names, int end, int limit_ms) {
    (void)names;
    WaitForSingleObject((HANDLE)(intptr_t)end, limit_ms < 0 ? INFINITE : (DWORD)limit_ms);
}

void intra_watch_end(int end) { SetEvent((HANDLE)(intptr_t)end); }
