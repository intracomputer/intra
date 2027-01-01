// The window's bell on Windows (queue.blood): an event that is set when a connection has something for us. Its handle fits in
// 32 bits, as every handle there does, and stands where kqueue's descriptor does. A socket sets the event once for each
// thing that comes; what is there now, WSAPoll says.
#include <winsock2.h>
#include <windows.h>
#include <stdint.h>
#include <stdlib.h>

struct watched {
    HANDLE bell;
    int32_t fd;  // Blood's number for it
    SOCKET socket;
    SHORT wants;
};
static struct watched *all;
static size_t count, room;
static SRWLOCK lock = SRWLOCK_INIT;

static HANDLE handle_of(int32_t bell) { return (HANDLE)(intptr_t)bell; }

static void drop(size_t i) { all[i] = all[--count]; }

int32_t link_bell_new(void) {
    HANDLE it = CreateEventW(NULL, TRUE, FALSE, NULL);
    return it ? (int32_t)(intptr_t)it : -1;
}

void link_bell_watch(int32_t bell, int32_t fd, uint64_t socket, int32_t writing, int32_t on) {
    SOCKET s = (SOCKET)socket;
    AcquireSRWLockExclusive(&lock);
    // A closed one's number is given again: what was kept of it goes.
    for (size_t i = count; i-- > 0;)
        if (all[i].fd == fd || all[i].socket == s) drop(i);
    if (on && count == room) {
        size_t more = room ? room * 2 : 16;
        struct watched *grown = realloc(all, more * sizeof *all);
        if (grown) all = grown, room = more;
    }
    if (on && count < room) all[count++] = (struct watched){ handle_of(bell), fd, s, writing ? POLLWRNORM : POLLRDNORM };
    ReleaseSRWLockExclusive(&lock);
    WSAEventSelect(s, on ? handle_of(bell) : NULL, !on ? 0 : writing ? FD_CONNECT | FD_WRITE | FD_CLOSE : FD_READ | FD_CLOSE);
}

int32_t link_bell_ready(int32_t bell, int32_t *fds, int32_t most, int32_t ms) {
    HANDLE it = handle_of(bell);
    // Before the look, so that what comes after it rings again.
    ResetEvent(it);
    AcquireSRWLockShared(&lock);
    WSAPOLLFD *asks = count ? malloc(count * sizeof *asks) : NULL;
    int32_t *whose = count ? malloc(count * sizeof *whose) : NULL;
    ULONG n = 0;
    for (size_t i = 0; asks && whose && i < count; i++)
        if (all[i].bell == it) {
            whose[n] = all[i].fd;
            asks[n++] = (WSAPOLLFD){ .fd = all[i].socket, .events = all[i].wants };
        }
    ReleaseSRWLockShared(&lock);
    int32_t found = 0;
    if (!n) {
        if (ms > 0) Sleep((DWORD)ms);
    } else if (WSAPoll(asks, n, ms) > 0) {
        for (ULONG i = 0; i < n; i++) {
            if (asks[i].revents & POLLNVAL) {
                AcquireSRWLockExclusive(&lock);
                for (size_t k = count; k-- > 0;)
                    if (all[k].bell == it && all[k].socket == asks[i].fd) drop(k);
                ReleaseSRWLockExclusive(&lock);
            } else if (asks[i].revents) {
                if (found < most) fds[found++] = whose[i];
                else SetEvent(it);
            }
        }
    }
    free(asks);
    free(whose);
    return found;
}

void link_bell_close(int32_t bell) {
    HANDLE it = handle_of(bell);
    AcquireSRWLockExclusive(&lock);
    for (size_t i = count; i-- > 0;)
        if (all[i].bell == it) drop(i);
    ReleaseSRWLockExclusive(&lock);
    CloseHandle(it);
}
