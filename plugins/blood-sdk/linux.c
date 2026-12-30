// The Linux half of what the SDK asks the system for. The Mac's half is libSystem, so only a Linux build compiles this.
// A function under a Mac name (renameatx_np, proc_pidinfo, clonefile) answers what our Blood asks of it and no more.
// What Linux has under the same name with other numbers is under an intra_ name, and the Blood picks it by the platform.
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <linux/fs.h>
#include <signal.h>
#include <spawn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <unistd.h>

// ---- Children ----

/// Starts `path` in a session of its own. `fds[0..3]` are what the child has as 0 to 3: a descriptor of ours, or
/// FD_NULL, FD_LOG (the file `log`, appended to), FD_KEEP (ours of the same number) or FD_NONE. It gets no other one.
/// `child_too`: SIGCHLD is put back to its default as well. 0, or the errno.
enum { FD_NULL = -1, FD_LOG = -2, FD_KEEP = -3, FD_NONE = -4 };

int intra_spawn(int *pid, const char *path, char *const argv[], char *const envp[], const char *cwd, const char *log,
                const int32_t *fds, int child_too) {
    posix_spawn_file_actions_t actions;
    posix_spawnattr_t attrs;
    int code = posix_spawn_file_actions_init(&actions);
    if (code) return code;
    code = posix_spawnattr_init(&attrs);
    if (code) {
        posix_spawn_file_actions_destroy(&actions);
        return code;
    }
    int top = 2;
    for (int at = 0; at < 4 && !code; at++) {
        int from = fds[at];
        if (from == FD_NONE) continue;
        top = at > top ? at : top;
        if (from == FD_NULL)
            code = posix_spawn_file_actions_addopen(&actions, at, "/dev/null", at ? O_WRONLY : O_RDONLY, 0);
        else if (from == FD_LOG)
            code = posix_spawn_file_actions_addopen(&actions, at, log, O_WRONLY | O_CREAT | O_APPEND, 0600);
        else // A dup onto itself clears close-on-exec, which is what keeping one takes.
            code = posix_spawn_file_actions_adddup2(&actions, from == FD_KEEP ? at : from, at);
    }
    if (!code && cwd[0]) code = posix_spawn_file_actions_addchdir_np(&actions, cwd);
    if (!code) code = posix_spawn_file_actions_addclosefrom_np(&actions, top + 1);
    sigset_t none, defaults;
    sigemptyset(&none);
    sigemptyset(&defaults);
    sigaddset(&defaults, SIGINT);
    sigaddset(&defaults, SIGPIPE);
    sigaddset(&defaults, SIGTERM);
    if (child_too) sigaddset(&defaults, SIGCHLD);
    if (!code) code = posix_spawnattr_setflags(&attrs, POSIX_SPAWN_SETSIGDEF | POSIX_SPAWN_SETSIGMASK | POSIX_SPAWN_SETSID);
    if (!code) code = posix_spawnattr_setsigmask(&attrs, &none);
    if (!code) code = posix_spawnattr_setsigdefault(&attrs, &defaults);
    pid_t made = 0;
    if (!code) code = posix_spawnp(&made, path, &actions, &attrs, argv, envp);
    if (!code) *pid = made;
    posix_spawn_file_actions_destroy(&actions);
    posix_spawnattr_destroy(&attrs);
    return code;
}

// ---- The program's own end, and who calls it ----

/// A descriptor that can be read once the process `pid` has ended; -1 when it can't be watched.
int intra_watch(int pid) { return (int)syscall(SYS_pidfd_open, pid, 0); }

/// The pid at the other end of a Unix socket, as the kernel kept it when the connection was made; -1 when it can't be
/// told, or when it is another user's.
int intra_peer_pid(int io) {
    struct ucred peer;
    socklen_t length = sizeof peer;
    if (getsockopt(io, SOL_SOCKET, SO_PEERCRED, &peer, &length) != 0 || length != sizeof peer) return -1;
    return peer.uid == geteuid() ? peer.pid : -1;
}

// ---- Folders and files ----

/// The Mac's rename that replaces nothing: `flags` is RENAME_EXCL (4), the only one asked for.
int renameatx_np(int from_dir, const char *from, int to_dir, const char *to, unsigned flags) {
    if (flags != 4) {
        errno = EINVAL;
        return -1;
    }
    return renameat2(from_dir, from, to_dir, to, RENAME_NOREPLACE);
}

static int copy_bytes(int from, int to) {
    if (ioctl(to, FICLONE, from) == 0) return 0;
    char some[65536];
    for (;;) {
        ssize_t n = read(from, some, sizeof some);
        if (n == 0) return 0;
        if (n < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        for (ssize_t at = 0; at < n;) {
            ssize_t took = write(to, some + at, (size_t)(n - at));
            if (took < 0) {
                if (errno == EINTR) continue;
                return -1;
            }
            at += took;
        }
    }
}

static int clone_at(int from_dir, const char *from, int to_dir, const char *to) {
    struct stat it;
    if (fstatat(from_dir, from, &it, AT_SYMLINK_NOFOLLOW) != 0) return -1;
    struct timespec times[2] = {it.st_atim, it.st_mtim};
    if (S_ISLNK(it.st_mode)) {
        char at[4096];
        ssize_t n = readlinkat(from_dir, from, at, sizeof at - 1);
        if (n < 0) return -1;
        at[n] = 0;
        if (symlinkat(at, to_dir, to) != 0) return -1;
        utimensat(to_dir, to, times, AT_SYMLINK_NOFOLLOW);
        return 0;
    }
    if (S_ISDIR(it.st_mode)) {
        if (mkdirat(to_dir, to, 0700) != 0) return -1;
        int source = openat(from_dir, from, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
        int target = openat(to_dir, to, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
        DIR *all = source < 0 || target < 0 ? NULL : fdopendir(source);
        int bad = all == NULL;
        for (struct dirent *one; !bad && (errno = 0, one = readdir(all));) {
            if (strcmp(one->d_name, ".") && strcmp(one->d_name, "..")) bad = clone_at(source, one->d_name, target, one->d_name) != 0;
        }
        bad = bad || errno != 0 || fchmod(target, it.st_mode & 07777) != 0;
        if (!bad) futimens(target, times);
        int why = errno;
        if (all) closedir(all);
        else if (source >= 0) close(source);
        if (target >= 0) close(target);
        errno = why;
        return bad ? -1 : 0;
    }
    if (!S_ISREG(it.st_mode)) {
        errno = ENOTSUP;
        return -1;
    }
    int source = openat(from_dir, from, O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
    if (source < 0) return -1;
    int target = openat(to_dir, to, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    int bad = target < 0 || copy_bytes(source, target) != 0 || fchmod(target, it.st_mode & 07777) != 0;
    if (!bad) futimens(target, times);
    int why = errno;
    close(source);
    if (target >= 0) close(target);
    errno = why;
    return bad ? -1 : 0;
}

/// A file or a whole folder at `to`, which must not be there: blocks shared where the disk can, copied where not.
int clonefile(const char *from, const char *to, uint32_t flags) {
    (void)flags; // CLONE_NOFOLLOW, which this always is.
    return clone_at(AT_FDCWD, from, AT_FDCWD, to);
}

// ---- Processes, from /proc ----

static uint32_t owner_of(const char *name) {
    char at[64];
    struct stat it;
    snprintf(at, sizeof at, "/proc/%s", name);
    return stat(at, &it) == 0 ? it.st_uid : UINT32_MAX;
}

/// PROC_UID_ONLY (4) alone: the pids of `uid`'s processes, four bytes each. Answers the bytes written.
int proc_listpids(uint32_t kind, uint32_t uid, void *out, int room) {
    if (kind != 4) return 0;
    DIR *all = opendir("/proc");
    if (!all) return 0;
    int n = 0;
    for (struct dirent *one; (one = readdir(all)) && n + 4 <= room;) {
        int32_t pid = atoi(one->d_name);
        if (pid <= 0 || owner_of(one->d_name) != uid) continue;
        memcpy((char *)out + n, &pid, 4);
        n += 4;
    }
    closedir(all);
    return n;
}

/// PROC_PIDVNODEPATHINFO (9) alone: the folder the process is in, where `struct proc_vnodepathinfo` has it. Any other
/// question is answered 0, as for a process that is gone.
int proc_pidinfo(int pid, int what, uint64_t arg, void *out, int room) {
    (void)arg;
    if (what != 9 || room < 2352) return 0;
    char at[64], folder[1024];
    snprintf(at, sizeof at, "/proc/%d/cwd", pid);
    ssize_t n = readlink(at, folder, sizeof folder - 1);
    if (n <= 0) return 0;
    memset(out, 0, 2352);
    memcpy((char *)out + 152, folder, (size_t)n);
    return 2352;
}

int proc_listchildpids(int parent, void *out, int room) {
    DIR *all = opendir("/proc");
    if (!all) return -1;
    int found = 0;
    for (struct dirent *one; (one = readdir(all));) {
        int32_t pid = atoi(one->d_name);
        if (pid <= 0) continue;
        char at[64], said[512];
        snprintf(at, sizeof at, "/proc/%d/stat", pid);
        int fd = open(at, O_RDONLY | O_CLOEXEC);
        if (fd < 0) continue;
        ssize_t n = read(fd, said, sizeof said - 1);
        close(fd);
        if (n <= 0) continue;
        said[n] = 0;
        // The name stands in brackets and may hold any byte, so the fields are read after its last one.
        char *after = strrchr(said, ')');
        int of = 0;
        if (!after || sscanf(after + 1, " %*c %d", &of) != 1 || of != parent) continue;
        if ((found + 1) * 4 <= room) memcpy((char *)out + found * 4, &pid, 4);
        found++;
    }
    closedir(all);
    return found;
}

int proc_pidpath(int pid, void *out, uint32_t room) {
    char at[64];
    snprintf(at, sizeof at, "/proc/%d/exe", pid);
    if (room < 2) return 0;
    ssize_t n = readlink(at, out, room - 1);
    if (n <= 0) return 0;
    ((char *)out)[n] = 0;
    return (int)n;
}

/// Signals the group `leader` leads. 1: somebody alive was there. Linux's `kill` also succeeds on a group of which
/// only the uncollected dead are left, the leader before its `waitpid` among them, so those are not counted: who waits
/// for a group to empty would wait for good.
int intra_signal_group(int leader, int number) {
    // Looked at before the signal: after a SIGKILL that worked there would be nobody to find.
    DIR *all = opendir("/proc");
    if (!all) return kill(-leader, number) == 0;
    int alive = 0;
    for (struct dirent *one; !alive && (one = readdir(all));) {
        if (atoi(one->d_name) <= 0) continue;
        char at[64], said[512];
        snprintf(at, sizeof at, "/proc/%d/stat", atoi(one->d_name));
        int fd = open(at, O_RDONLY | O_CLOEXEC);
        if (fd < 0) continue;
        ssize_t n = read(fd, said, sizeof said - 1);
        close(fd);
        if (n <= 0) continue;
        said[n] = 0;
        char *after = strrchr(said, ')');
        char state = 0;
        int group = 0;
        alive = after && sscanf(after + 1, " %c %*d %d", &state, &group) == 2 && group == leader && state != 'Z' && state != 'X';
    }
    closedir(all);
    return kill(-leader, number) == 0 && alive;
}
