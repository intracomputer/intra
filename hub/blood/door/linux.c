// The Linux half of conn.blood's one setting.
#include <sys/resource.h>

/// Room for 10,240 descriptors, or as many as the hard limit allows: nobody may raise that one here.
void intra_many_descriptors(void) {
    struct rlimit limit;
    if (getrlimit(RLIMIT_NOFILE, &limit) != 0) return;
    limit.rlim_cur = limit.rlim_max < 10240 ? limit.rlim_max : 10240;
    setrlimit(RLIMIT_NOFILE, &limit);
}
