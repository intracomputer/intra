// The Linux half of `trust`. Random numbers are the kernel's. What only macOS can do (code signatures, the Network
// library's TLS, keys) is refused by the Blood before it calls anything, so those names only have to link: reaching
// one ends the hub. None answers 0, which some of them mean as "the signature holds".
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <poll.h>
#include <pwd.h>
#include <openssl/err.h>
#include <openssl/ssl.h>
#include <pthread.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/random.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

/// 0 when all `n` bytes are drawn, as the Mac's answers.
int SecRandomCopyBytes(const void *rnd, size_t n, uint8_t *out) {
    (void)rnd;
    for (size_t at = 0; at < n;) {
        ssize_t got = getrandom(out + at, n - at, 0);
        if (got < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        at += (size_t)got;
    }
    return 0;
}

/// 0 when both hold the same, in a time that depends on `n` alone.
int timingsafe_bcmp(const void *a, const void *b, size_t n) {
    const volatile uint8_t *one = a, *other = b;
    uint8_t differs = 0;
    for (size_t i = 0; i < n; i++) differs |= one[i] ^ other[i];
    return differs != 0;
}

/// The home the system names for this user, whatever HOME says: its length, 0 when there is none or it does not fit.
int intra_trust_home(uint8_t *out, int room) {
    struct passwd *it = getpwuid(geteuid());
    size_t n = it && it->pw_dir ? strlen(it->pw_dir) : 0;
    if (n == 0 || n > (size_t)room) return 0;
    memcpy(out, it->pw_dir, n);
    return (int)n;
}

static int is_ours(const struct stat *it) { return it->st_uid == 0 || it->st_uid == geteuid(); }

/// 1 when `path` is a file that only this user and root can change, in folders where only they can put another in its
/// place. A folder anybody writes is let by when it is sticky, as /tmp is. `path` is resolved: no link in it.
int intra_trust_owned(const char *path) {
    char at[4096];
    struct stat it;
    size_t n = strlen(path);
    if (path[0] != '/' || n >= sizeof at || lstat(path, &it) != 0) return 0;
    if (!S_ISREG(it.st_mode) || !is_ours(&it) || (it.st_mode & 022)) return 0;
    memcpy(at, path, n + 1);
    for (;;) {
        char *slash = strrchr(at, '/');
        slash[slash == at] = 0;
        if (lstat(at, &it) != 0 || !S_ISDIR(it.st_mode) || !is_ours(&it)) return 0;
        if ((it.st_mode & 022) && !(it.st_mode & S_ISVTX)) return 0;
        if (!at[1]) return 1;
    }
}

// ---- The browser this hub belongs to (press.blood; what stands there and what stays open: LINUX.md) ----

/// The inode of the one socket that listens on `port` of 127.0.0.1, or with `to` of the connection from `port` to
/// 127.0.0.1:`to`. 0: there is none, or not one alone. -1: it is another user's.
static long long socket_of(int port, int to) {
    // As the kernel writes 127.0.0.1 here.
    const unsigned here = 0x0100007F;
    long long found = 0;
    int count = 0;
    static const char *const tables[] = { "/proc/net/tcp", "/proc/net/tcp6" };
    for (int table = 0; table < 2; table++) {
        FILE *f = fopen(tables[table], "re");
        if (!f) {
            if (table && errno == ENOENT) continue;
            return 0;
        }
        char line[512];
        while (fgets(line, sizeof line, f)) {
            char local[40], remote[40];
            unsigned local_port, remote_port, state, uid;
            unsigned long long inode;
            if (sscanf(line, " %*u: %32[0-9A-F]:%x %32[0-9A-F]:%x %x %*x:%*x %*x:%*x %*x %u %*u %llu", local, &local_port,
                       remote, &remote_port, &state, &uid, &inode) != 7 || local_port != (unsigned)port) continue;
            int v4 = strlen(local) == 8 && strtoul(local, NULL, 16) == here;
            // 0A listens, 01 is established. A listener on any address counts, so that none stands beside the browser's.
            if (to ? state != 1 || remote_port != (unsigned)to || !v4 || strtoul(remote, NULL, 16) != here : state != 0x0A)
                continue;
            count++;
            found = !to && !v4 ? 0 : uid != geteuid() ? -1 : (long long)inode;
        }
        fclose(f);
    }
    return count == 1 ? found : 0;
}

/// The one process of this user that has the socket, and under which number; 0 when none has, or more than one.
static int holder_of(long long inode, int *fd) {
    char want[48], path[96], got[48];
    snprintf(want, sizeof want, "socket:[%lld]", inode);
    DIR *all = opendir("/proc");
    if (!all) return 0;
    int pid = 0, count = 0;
    for (struct dirent *one; (one = readdir(all));) {
        int id = atoi(one->d_name);
        if (id <= 0) continue;
        snprintf(path, sizeof path, "/proc/%d/fd", id);
        DIR *open_ones = opendir(path);
        if (!open_ones) continue;
        int has = 0;
        for (struct dirent *each; !has && (each = readdir(open_ones));) {
            ssize_t n = readlinkat(dirfd(open_ones), each->d_name, got, sizeof got - 1);
            if (n <= 0) continue;
            got[n] = 0;
            if (!strcmp(got, want)) has = 1, *fd = atoi(each->d_name);
        }
        closedir(open_ones);
        if (has) pid = id, count++;
    }
    closedir(all);
    return count == 1 ? pid : 0;
}

/// The start of a file under /proc/<pid>, ended by 0: its length, -1 when it can't be read.
static int proc_text(int pid, const char *name, char *out, int room) {
    char path[96];
    snprintf(path, sizeof path, "/proc/%d/%s", pid, name);
    int f = open(path, O_RDONLY | O_CLOEXEC);
    if (f < 0) return -1;
    int n = 0;
    for (ssize_t got; n < room - 1 && (got = read(f, out + n, (size_t)(room - 1 - n))) != 0; n += (int)got)
        if (got < 0) {
            close(f);
            return -1;
        }
    close(f);
    out[n] = 0;
    return n;
}

/// Who started `pid` (field 4 of its stat) and when, in clock ticks since the machine's start (field 22).
static int stat_of(int pid, int *parent, unsigned long long *started) {
    char text[1024];
    if (proc_text(pid, "stat", text, sizeof text) < 0) return 0;
    // The name, field 2, may hold anything: what follows its last bracket is counted.
    char *at = strrchr(text, ')');
    return at && sscanf(at + 1,
                        " %*c %d %*d %*d %*d %*d %*u %*u %*u %*u %*u %*u %*u %*d %*d %*d %*d %*d %*d %llu",
                        parent, started) == 2;
}

/// Whether `pid` runs the very file `want`.
static int runs_file(int pid, const struct stat *want) {
    char path[96];
    struct stat it;
    snprintf(path, sizeof path, "/proc/%d/exe", pid);
    return stat(path, &it) == 0 && it.st_dev == want->st_dev && it.st_ino == want->st_ino;
}

/// 1 when root alone can change what stands at `path`: the file and every folder above it are root's, and nobody else
/// writes them. So whatever was ever at that path, root put it there.
static int only_roots(const char *path) {
    char at[4096];
    struct stat it;
    size_t n = strlen(path);
    if (path[0] != '/' || n >= sizeof at) return 0;
    memcpy(at, path, n + 1);
    for (;;) {
        if (lstat(at, &it) != 0 || it.st_uid != 0 || (it.st_mode & 022)) return 0;
        if (!at[1]) return 1;
        char *slash = strrchr(at, '/');
        slash[slash == at] = 0;
    }
}

/// The installed browsers this hub has seen at its path, each held open: a held file's device and number can be no other
/// file's. By them alone a browser is known after a system's update took its file away, as what the kernel calls a program,
/// and who owns it, are whatever a file system of this user's own making says.
static struct { int held; struct stat it; } seen[8];
static int seen_next, seen_full;
static pthread_mutex_t seeing = PTHREAD_MUTEX_INITIALIZER;

static int is_file(const struct stat *a, const struct stat *b) { return a->st_dev == b->st_dev && a->st_ino == b->st_ino; }

/// 1 when `it` is one of the files held.
static int was_seen(const struct stat *it) {
    int found = 0;
    for (int i = 0; i < (seen_full ? 8 : seen_next); i++) found |= is_file(&seen[i].it, it);
    return found;
}

/// Holds the browser that stands at `path` now, where root alone can change it: the file and every folder above it are
/// root's. Asked at the hub's start and before each look. The oldest of eight is let go.
void intra_trust_keep_browser(const char *path) {
    struct stat it, there;
    int file = open(path, O_PATH | O_NOFOLLOW | O_CLOEXEC);
    if (file < 0) return;
    // The file opened is the one that was looked at by its name.
    if (fstat(file, &it) != 0 || !S_ISREG(it.st_mode) || !only_roots(path) || lstat(path, &there) != 0 || !is_file(&it, &there)) {
        close(file);
        return;
    }
    pthread_mutex_lock(&seeing);
    if (was_seen(&it)) {
        close(file);
    } else {
        if (seen_full) close(seen[seen_next].held);
        seen[seen_next].held = file;
        seen[seen_next].it = it;
        seen_next = (seen_next + 1) % 8;
        seen_full |= !seen_next;
    }
    pthread_mutex_unlock(&seeing);
}

/// 1 when `pid` runs one of the installed browsers this hub holds, whether its file is still on the disk or not.
static int runs_seen(int pid) {
    char path[96];
    struct stat it;
    snprintf(path, sizeof path, "/proc/%d/exe", pid);
    if (stat(path, &it) != 0) return 0;
    pthread_mutex_lock(&seeing);
    int found = was_seen(&it);
    pthread_mutex_unlock(&seeing);
    return found;
}

/// What the kernel calls the program `pid` runs: 0 when it can't be told, 1 when it is `path`, 2 when it was at `path`
/// and another file is there now, or none.
static int named(int pid, const char *path) {
    char at[96], runs[4096];
    snprintf(at, sizeof at, "/proc/%d/exe", pid);
    ssize_t n = readlink(at, runs, sizeof runs - 1);
    if (n <= 0) return 0;
    runs[n] = 0;
    size_t long_ = strlen(path);
    if (strncmp(runs, path, long_)) return 0;
    return !runs[long_] ? 1 : !strcmp(runs + long_, " (deleted)") ? 2 : 0;
}

static int look_at(int pid, int fd, int to, const char *path, const struct stat *want, uint64_t since, int hub) {
    char text[8192], at[96], one[64], mine[64];
    // This user's by all four numbers, and in the hub's own namespaces: outside any sandbox or container.
    if (proc_text(pid, "status", text, sizeof text) < 0) return 2;
    char *uid = strstr(text, "\nUid:");
    unsigned a, b, c, d, me = geteuid();
    if (!uid || sscanf(uid + 5, "%u %u %u %u", &a, &b, &c, &d) != 4 || a != me || b != me || c != me || d != me) return 4;
    static const char *const spaces[] = { "user", "mnt", "pid", "net" };
    for (int i = 0; i < 4; i++) {
        snprintf(at, sizeof at, "/proc/%d/ns/%s", pid, spaces[i]);
        ssize_t n = readlink(at, one, sizeof one - 1);
        snprintf(at, sizeof at, "/proc/self/ns/%s", spaces[i]);
        ssize_t m = readlink(at, mine, sizeof mine - 1);
        if (n <= 0 || m <= 0) return 2;
        if (n != m || memcmp(one, mine, (size_t)n)) return 4;
    }
    // The very file, from the very path: a second name of it, or a copy, is another program. Or an installed browser this
    // hub holds: the one from before a system's update, which the person goes on using until they close it.
    int called = named(pid, path);
    if (!called) {
        snprintf(at, sizeof at, "/proc/%d/exe", pid);
        char one_;
        if (readlink(at, &one_, 1) <= 0) return 2;
    }
    if (!(called == 1 && runs_file(pid, want)) && !runs_seen(pid)) return 5;
    // None of the browser's own children: not started with --type=, and nothing above it runs the browser. Chromium
    // writes its command line over as one text, so the switch is looked for anywhere in it, and a line that does not
    // fit is not one that was read.
    int length = proc_text(pid, "cmdline", text, sizeof text);
    if (length <= 0) return 2;
    for (int i = 0; i < length; i++)
        if (!text[i]) text[i] = ' ';
    if (length >= (int)sizeof text - 1 || strstr(text, " --type=")) return 6;
    int parent = 0;
    unsigned long long started = 0, above;
    if (!stat_of(pid, &parent, &started)) return 2;
    for (int up = parent, turn = 0; up > 1; turn++) {
        if (up == hub || turn == 64) return 7;
        if (runs_file(up, want) || runs_seen(up) || named(up, path)) return 6;
        if (!stat_of(up, &up, &above)) return 7;
    }
    // It made the socket itself: one handed to it at its start could not close on the next.
    snprintf(at, sizeof at, "fdinfo/%d", fd);
    if (proc_text(pid, at, text, sizeof text) < 0) return 2;
    char *flags = strstr(text, "flags:");
    if (!flags || !(strtoul(flags + 6, NULL, 8) & O_CLOEXEC)) return 8;
    if (to) {
        // And was there before the connection it speaks on. Its start is rounded down to a tick, so one tick is added.
        struct timespec now, up_for;
        if (clock_gettime(CLOCK_REALTIME, &now) || clock_gettime(CLOCK_BOOTTIME, &up_for)) return 2;
        long long boot = (now.tv_sec - up_for.tv_sec) * 1000000LL + (now.tv_nsec - up_for.tv_nsec) / 1000;
        long hz = sysconf(_SC_CLK_TCK);
        if (hz <= 0 || boot + (long long)((started + 1) * 1000000ULL / (unsigned long long)hz) + 1000 >= (long long)since) return 8;
    }
    return 0;
}

/// 1 when no user but this one and root can change a library that stands beside the browser.
static int libraries_beside(const char *path) {
    char folder[4096], one[4096], resolved[PATH_MAX];
    snprintf(folder, sizeof folder, "%s", path);
    char *slash = strrchr(folder, '/');
    if (!slash) return 0;
    *slash = 0;
    DIR *all = opendir(folder);
    if (!all) return 0;
    int good = 1;
    for (struct dirent *it; good && (it = readdir(all));) {
        if (!strstr(it->d_name, ".so")) continue;
        good = snprintf(one, sizeof one, "%s/%s", folder, it->d_name) < (int)sizeof one && realpath(one, resolved)
            && intra_trust_owned(resolved);
    }
    closedir(all);
    return good;
}

/// Why it is not the browser at `path` that listens on `port` of this machine, or with `to` that made the connection from
/// `port` to `to`, which the hub `hub` took at `since` (microseconds since 1970): 0 when it is, 1 nobody does, or not
/// alone, 2 it can't be looked at, 3 it changed while it was looked at, 4 another user or a sandbox, 5 another program,
/// 6 one of the browser's children, 7 this hub had it started, 8 it was handed the socket, or came after the connection,
/// 9 others can change a library beside it.
int intra_trust_browser(int port, int to, const char *path, uint64_t since, int hub) {
    struct stat want;
    char resolved[PATH_MAX];
    intra_trust_keep_browser(path);
    // The path the hub was installed with, with no link in it: what the kernel says a process runs has none.
    if (!realpath(path, resolved) || strcmp(resolved, path) || lstat(path, &want) != 0) return 5;
    long long inode = socket_of(port, to);
    if (inode <= 0) return inode ? 4 : 1;
    int fd = -1;
    int pid = holder_of(inode, &fd);
    if (!pid) return 1;
    // Held to the end, so that a number used again is seen.
    int held = (int)syscall(SYS_pidfd_open, pid, 0);
    if (held < 0) return 2;
    int why = look_at(pid, fd, to, path, &want, since, hub);
    if (!why && !libraries_beside(path)) why = 9;
    if (!why) {
        struct pollfd ended = { .fd = held, .events = POLLIN };
        int again = -1;
        if (poll(&ended, 1, 0) != 0 || socket_of(port, to) != inode || holder_of(inode, &again) != pid || again != fd) why = 3;
    }
    close(held);
    return why;
}

// ---- The line's TLS (line_tls.blood): a client of TLS 1.3 over a socket that doesn't block ----

enum { WANT_READ = -1, WANT_WRITE = -2 };

/// A connection that trusts what this machine trusts, for `host` alone; 0 with none.
SSL *intra_trust_tls_begin(uint64_t socket, const char *host) {
    // OpenSSL writes with `write`: on a connection the other side reset, that would end the hub. Children get it back (intra_spawn).
    signal(SIGPIPE, SIG_IGN);
    SSL *tls = NULL;
    SSL_CTX *all = SSL_CTX_new(TLS_client_method());
    if (all && *host && SSL_CTX_set_min_proto_version(all, TLS1_3_VERSION) == 1 && SSL_CTX_set_default_verify_paths(all) == 1) {
        SSL_CTX_set_verify(all, SSL_VERIFY_PEER, NULL);
        SSL_CTX_set_mode(all, SSL_MODE_ENABLE_PARTIAL_WRITE | SSL_MODE_ACCEPT_MOVING_WRITE_BUFFER);
        tls = SSL_new(all);
    }
    SSL_CTX_free(all);
    if (tls && (SSL_set_tlsext_host_name(tls, host) != 1 || SSL_set1_host(tls, host) != 1 || SSL_set_fd(tls, (int)socket) != 1)) {
        SSL_free(tls);
        tls = NULL;
    }
    return tls;
}

static int told(SSL *tls, int n) {
    if (n > 0) return n;
    switch (SSL_get_error(tls, n)) {
    case SSL_ERROR_WANT_READ: return WANT_READ;
    case SSL_ERROR_WANT_WRITE: return WANT_WRITE;
    default: return 0;
    }
}

int intra_trust_tls_shake(SSL *tls) {
    ERR_clear_error();
    return told(tls, SSL_connect(tls));
}

int intra_trust_tls_read(SSL *tls, uint8_t *into, int n) {
    ERR_clear_error();
    return told(tls, SSL_read(tls, into, n));
}

int intra_trust_tls_write(SSL *tls, const uint8_t *bytes, int n) {
    ERR_clear_error();
    return told(tls, SSL_write(tls, bytes, n));
}

int intra_trust_tls_verified(SSL *tls) { return (int)SSL_get_verify_result(tls); }

void intra_trust_tls_end(SSL *tls) {
    if (SSL_is_init_finished(tls)) SSL_shutdown(tls);
    ERR_clear_error();
    SSL_free(tls);
}

/// A process's open files: none is told here.
int proc_pidfdinfo(int pid, int fd, int what, void *out, int room) {
    (void)pid;
    (void)fd;
    (void)what;
    (void)out;
    (void)room;
    return 0;
}

#define MAC_ONLY(name) void name(void) { abort(); }
MAC_ONLY(CFDataCreate)
MAC_ONLY(CFDataGetBytePtr)
MAC_ONLY(CFDataGetLength)
MAC_ONLY(CFDictionaryCreate)
MAC_ONLY(CFRelease)
MAC_ONLY(CFStringCreateWithBytes)
MAC_ONLY(SecItemAdd)
MAC_ONLY(SecItemCopyMatching)
MAC_ONLY(SecItemDelete)
MAC_ONLY(dispatch_data_create)
MAC_ONLY(dispatch_data_create_map)
MAC_ONLY(dispatch_release)
MAC_ONLY(dispatch_retain)
MAC_ONLY(nw_connection_cancel)
MAC_ONLY(nw_connection_copy_endpoint)
MAC_ONLY(nw_connection_force_cancel)
MAC_ONLY(nw_connection_receive)
MAC_ONLY(nw_connection_send)
MAC_ONLY(nw_connection_set_queue)
MAC_ONLY(nw_connection_set_state_changed_handler)
MAC_ONLY(nw_connection_start)
MAC_ONLY(nw_endpoint_copy_address_string)
MAC_ONLY(nw_endpoint_get_port)
MAC_ONLY(nw_listener_cancel)
MAC_ONLY(nw_release)
