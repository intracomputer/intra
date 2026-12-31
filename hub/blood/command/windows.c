// The Windows half of `intra mcp`'s wait for its client. `std.sys.Poll` waits on sockets alone there, and a client's
// stdin is a pipe: a thread of its own reads it, and the wait is for that thread.
#include <windows.h>

static HANDLE ready, taken;
static unsigned char held[65536];
static DWORD holds, at;

static DWORD WINAPI read_on(LPVOID unused) {
    (void)unused;
    HANDLE in = GetStdHandle(STD_INPUT_HANDLE);
    for (;;) {
        DWORD n = 0;
        if (!ReadFile(in, held, sizeof held, &n, NULL)) n = 0;
        holds = n;
        at = 0;
        SetEvent(ready);
        // 0 bytes is the end: it stays told, and nothing more is read.
        if (n == 0) return 0;
        WaitForSingleObject(taken, INFINITE);
    }
}

/// Up to `room` bytes of stdin into `into`, waiting `limit_ms` at most: how many, 0 at its end, -1 with none in time.
/// One task's. Once it was asked, nothing else may read stdin.
int intra_command_input(unsigned char *into, int room, int limit_ms) {
    if (!ready) {
        ready = CreateEventW(NULL, FALSE, FALSE, NULL);
        taken = CreateEventW(NULL, FALSE, FALSE, NULL);
        HANDLE reader = ready && taken ? CreateThread(NULL, 0, read_on, NULL, 0, NULL) : NULL;
        if (!reader) return 0;
        CloseHandle(reader);
    }
    static int waiting = 1;
    if (waiting) {
        if (WaitForSingleObject(ready, limit_ms < 0 ? INFINITE : (DWORD)limit_ms) != WAIT_OBJECT_0) return -1;
        waiting = 0;
    }
    if (holds == 0) return 0;
    int n = (int)(holds - at) < room ? (int)(holds - at) : room;
    CopyMemory(into, held + at, (SIZE_T)n);
    at += (DWORD)n;
    if (at == holds) {
        waiting = 1;
        SetEvent(taken);
    }
    return n;
}
