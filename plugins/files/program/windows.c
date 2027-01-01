// The Windows half of what `files` asks the system for. PDF pictures are the Mac's alone (pdf.blood says so before it
// calls anything).
#include <errno.h>
#include <stdint.h>

/// What a file carries beside its bytes is not copied: nothing is saved on Windows until it is (write.blood refuses first).
int fcopyfile(int from, int to, void *state, uint32_t what) {
    (void)from;
    (void)to;
    (void)state;
    (void)what;
    errno = ENOSYS;
    return -1;
}
