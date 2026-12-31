// What the hub asks about a program's use (work.blood): no program runs on Windows yet, so there is none to tell of.
#include <stdint.h>

int proc_pid_rusage(int pid, int flavor, uint64_t *words) {
    (void)pid, (void)flavor, (void)words;
    return -1;
}

int mach_timebase_info(uint32_t *base) {
    base[0] = 1;
    base[1] = 1;
    return 0;
}
