// The Linux half of `trust`. Random numbers are the kernel's. What only macOS can do (code signatures, the Network
// library's TLS, keys) is refused by the Blood before it calls anything, so those names only have to link: reaching
// one ends the hub. None answers 0, which some of them mean as "the signature holds".
#define _GNU_SOURCE
#include <errno.h>
#include <openssl/err.h>
#include <openssl/ssl.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/random.h>
#include <sys/stat.h>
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

// ---- The line's TLS (line_tls.blood): a client of TLS 1.3 over a socket that doesn't block ----

enum { WANT_READ = -1, WANT_WRITE = -2 };

/// A connection that trusts what this machine trusts, for `host` alone; 0 with none.
SSL *intra_trust_tls_begin(int fd, const char *host) {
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
    if (tls && (SSL_set_tlsext_host_name(tls, host) != 1 || SSL_set1_host(tls, host) != 1 || SSL_set_fd(tls, fd) != 1)) {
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
