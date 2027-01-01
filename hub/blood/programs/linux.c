// The Linux half of what the hub asks about a program's use (work.blood), from /proc.
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

/// As the Mac's `rusage_info_v0`: user and system time at words 2 and 3, here in nanoseconds, resident bytes at 8.
int proc_pid_rusage(int pid, int flavor, uint64_t *words) {
    (void)flavor;
    char at[64], said[1024];
    snprintf(at, sizeof at, "/proc/%d/stat", pid);
    FILE *file = fopen(at, "r");
    if (!file) return -1;
    size_t n = fread(said, 1, sizeof said - 1, file);
    fclose(file);
    said[n] = 0;
    // The name stands in brackets and may hold any byte, so the fields are read after its last one.
    char *after = strrchr(said, ')');
    unsigned long user = 0, system = 0;
    long resident = 0;
    if (!after || sscanf(after + 1, " %*c %*d %*d %*d %*d %*d %*u %*u %*u %*u %*u %lu %lu %*d %*d %*d %*d %*d %*d %*u %*u %ld",
                         &user, &system, &resident) != 3) return -1;
    uint64_t tick = 1000000000ull / (uint64_t)sysconf(_SC_CLK_TCK);
    words[2] = user * tick;
    words[3] = system * tick;
    words[8] = (uint64_t)resident * (uint64_t)sysconf(_SC_PAGESIZE);
    return 0;
}

int mach_timebase_info(uint32_t *base) {
    base[0] = 1;
    base[1] = 1;
    return 0;
}
