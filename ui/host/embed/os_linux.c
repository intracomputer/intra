// What host.c asks of Linux (os.h).
#define _GNU_SOURCE
#include "os.h"
#include <dirent.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <spawn.h>
#include <sys/wait.h>
#include <unistd.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <xcb/xcb.h>

double os_now(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (double)t.tv_sec + (double)t.tv_nsec / 1e9;
}

void os_beside(char *out, size_t cap, const char *name) {
    Dl_info at;
    static const char here;
    const char *path = dladdr(&here, &at) && at.dli_fname ? at.dli_fname : "";
    const char *slash = strrchr(path, '/');
    snprintf(out, cap, "%.*s/%s", slash ? (int)(slash - path) : 1, slash ? path : ".", name);
}

void os_root(char *out, size_t cap) {
    out[0] = 0;
    FILE *f = fopen("/proc/self/cmdline", "re");
    if (!f) return;
    char *arg = NULL;
    size_t room = 0;
    while (getdelim(&arg, &room, 0, f) > 0) {
        const char *flag = arg[0] == '-' && arg[1] == '-' ? arg + 2 : arg[0] == '-' ? arg + 1 : NULL;
        if (flag && !strncmp(flag, "intra-root=", 11) && flag[11] == '/') snprintf(out, cap, "%s", flag + 11);
    }
    free(arg);
    fclose(f);
}

bool os_fresh(const char *root) {
    if (!root[0]) return false;
    struct stat s;
    if (lstat(root, &s) != 0) {
        if (errno != ENOENT) return false;
        char parent[PATH_BYTES];
        snprintf(parent, sizeof parent, "%s", root);
        char *slash = strrchr(parent, '/');
        if (!slash) return false;
        slash[slash == parent ? 1 : 0] = 0;
        return stat(parent, &s) == 0;
    }
    DIR *d = opendir(root);
    if (!d) return false;
    bool only = true;
    for (struct dirent *e; only && (e = readdir(d));) {
        only = !strcmp(e->d_name, ".") || !strcmp(e->d_name, "..") || os_ours(e->d_name);
    }
    closedir(d);
    return only;
}

extern char **environ;

struct Errand {
    pid_t program;
    const char *name;
    double since, soon;  // after `soon` seconds a program still there has done it, 0 for never
    // The Trash alone: what was put there, by its place and by which file it is.
    char path[PATH_BYTES];
    dev_t device;
    ino_t file;
};

static void *reap(void *program) {
    waitpid((pid_t)(intptr_t)program, NULL, 0);
    return NULL;
}

// A program of the desktop's with plain arguments, never through a shell. `argv` ends in NULL.
static Errand *run(char *const argv[], double soon) {
    Errand *e = calloc(1, sizeof *e);
    if (!e) return NULL;
    posix_spawn_file_actions_t files;
    posix_spawn_file_actions_init(&files);
    posix_spawn_file_actions_addclosefrom_np(&files, 3);
    int no = posix_spawnp(&e->program, argv[0], &files, NULL, argv, environ);
    posix_spawn_file_actions_destroy(&files);
    if (no) {
        fprintf(stderr, "intra: %s did not start: %s\n", argv[0], strerror(no));
        free(e);
        return NULL;
    }
    e->name = argv[0];
    e->since = os_now();
    e->soon = soon;
    return e;
}

// xdg-open says at once when nothing here opens what it was given; one that is still there after a second has opened it
// (some desktops run the browser inside it).
static Errand *hand(const char *what) { return run((char *[]){ "xdg-open", (char *)what, NULL }, 1); }

Errand *os_open(const char *url) { return !strncmp(url, "https://", 8) ? hand(url) : NULL; }

static xcb_atom_t atom(xcb_connection_t *x, const char *name) {
    xcb_intern_atom_reply_t *got = xcb_intern_atom_reply(x, xcb_intern_atom(x, 0, (uint16_t)strlen(name), name), NULL);
    xcb_atom_t is = got ? got->atom : XCB_ATOM_NONE;
    free(got);
    return is;
}

// The numbers of `name` on a window, yours to free; `n` says how many.
static uint32_t *numbers(xcb_connection_t *x, xcb_window_t at, const char *name, xcb_atom_t type, size_t *n) {
    *n = 0;
    xcb_get_property_reply_t *got = xcb_get_property_reply(x, xcb_get_property(x, 0, at, atom(x, name), type, 0, 1024), NULL);
    if (!got) return NULL;
    size_t bytes = got->format == 32 ? (size_t)xcb_get_property_value_length(got) : 0;
    uint32_t *all = bytes ? malloc(bytes) : NULL;
    if (all) {
        memcpy(all, xcb_get_property_value(got), bytes);
        *n = bytes / sizeof *all;
    }
    free(got);
    return all;
}

// X11 alone: Wayland gives the front only for a press in the app that has it.
void os_front(const char *parent) {
    xcb_connection_t *x = xcb_connect(NULL, NULL);
    if (!xcb_connection_has_error(x)) {
        xcb_window_t root = xcb_setup_roots_iterator(xcb_get_setup(x)).data->root;
        xcb_window_t ours = !strncmp(parent, "x11:", 4) ? (xcb_window_t)strtoul(parent + 4, NULL, 16) : XCB_WINDOW_NONE;
        size_t n = 0;
        uint32_t *all = ours ? NULL : numbers(x, root, "_NET_CLIENT_LIST_STACKING", XCB_ATOM_WINDOW, &n);
        while (!ours && n > 0) {
            size_t one = 0;
            uint32_t *program = numbers(x, all[--n], "_NET_WM_PID", XCB_ATOM_CARDINAL, &one);
            if (one && program[0] == (uint32_t)getpid()) ours = all[n];
            free(program);
        }
        free(all);
        if (ours) {
            // 2: the person wants it. A desktop may hold back an app that asks by itself.
            xcb_client_message_event_t ask = { .response_type = XCB_CLIENT_MESSAGE, .format = 32, .window = ours, .type = atom(x, "_NET_ACTIVE_WINDOW"), .data.data32 = { 2 } };
            xcb_send_event(x, 0, root, XCB_EVENT_MASK_SUBSTRUCTURE_NOTIFY | XCB_EVENT_MASK_SUBSTRUCTURE_REDIRECT, (const char *)&ask);
            xcb_flush(x);
        }
    }
    xcb_disconnect(x);
}

Errand *os_show(const char *folder) {
    struct stat s;
    return folder[0] == '/' && !stat(folder, &s) && S_ISDIR(s.st_mode) ? hand(folder) : NULL;
}

// The freedesktop Trash by `gio`, as Chromium does it: the person's file manager shows it and puts it back.
Errand *os_trash(const char *path) {
    struct stat s;
    if (path[0] != '/' || strlen(path) >= PATH_BYTES || lstat(path, &s)) return NULL;
    Errand *e = run((char *[]){ "gio", "trash", "--", (char *)path, NULL }, 0);
    if (!e) return NULL;
    snprintf(e->path, sizeof e->path, "%s", path);
    e->device = s.st_dev;
    e->file = s.st_ino;
    return e;
}

// The same file in `trash`'s files folder, whatever name it got there.
static bool found(const Errand *e, const char *trash, char *at, size_t cap) {
    char folder[PATH_BYTES + 64];
    snprintf(folder, sizeof folder, "%s/files", trash);
    DIR *d = opendir(folder);
    if (!d) return false;
    bool there = false;
    for (struct dirent *f; !there && (f = readdir(d));) {
        struct stat s;
        there = !fstatat(dirfd(d), f->d_name, &s, AT_SYMLINK_NOFOLLOW) && s.st_dev == e->device && s.st_ino == e->file &&
                (size_t)snprintf(at, cap, "%s/%s", folder, f->d_name) < cap;
    }
    closedir(d);
    return there;
}

// Where the Trash put it: the person's own Trash, else the one at the top of the disk the file is on.
static void trashed(const Errand *e, char *at, size_t cap) {
    char trash[PATH_BYTES + 32], home[PATH_BYTES], top[PATH_BYTES];
    const char *data = getenv("XDG_DATA_HOME");
    if (data && data[0] == '/') snprintf(trash, sizeof trash, "%s/Trash", data);
    else if (os_home(home, sizeof home)) snprintf(trash, sizeof trash, "%s/.local/share/Trash", home);
    else trash[0] = 0;
    if (found(e, trash, at, cap)) return;
    snprintf(top, sizeof top, "%s", e->path);
    // Up to the last folder that is still on that disk.
    for (char *slash; (slash = strrchr(top, '/'));) {
        char up[PATH_BYTES];
        snprintf(up, sizeof up, "%.*s", slash == top ? 1 : (int)(slash - top), top);
        struct stat s;
        if (!strcmp(up, top) || stat(up, &s) || s.st_dev != e->device) break;
        snprintf(top, sizeof top, "%s", up);
    }
    const char *in = strcmp(top, "/") ? top : "";
    snprintf(trash, sizeof trash, "%s/.Trash/%u", in, getuid());
    if (found(e, trash, at, cap)) return;
    snprintf(trash, sizeof trash, "%s/.Trash-%u", in, getuid());
    if (!found(e, trash, at, cap) && cap) at[0] = 0;
}

void os_unrun(Errand *e) {
    if (!e) return;
    pthread_t later;
    if (e->program && !pthread_create(&later, NULL, reap, (void *)(intptr_t)e->program)) pthread_detach(later);
    free(e);
}

int os_ran(Errand *e, char *at, size_t cap) {
    if (cap) at[0] = 0;
    int how = 0;
    pid_t ended = waitpid(e->program, &how, WNOHANG);
    if (!ended) {
        if (e->soon <= 0 || os_now() - e->since < e->soon) return 0;
        os_unrun(e);
        return 1;
    }
    // Below 0 Chromium reaped it, and there is nothing to ask.
    bool done = ended < 0 || (WIFEXITED(how) && !WEXITSTATUS(how));
    if (!done) fprintf(stderr, "intra: %s could not do it (it answered %d)\n", e->name, WIFEXITED(how) ? WEXITSTATUS(how) : -1);
    if (e->path[0]) {
        // Reaped or not, the file says whether it went.
        struct stat s;
        done = lstat(e->path, &s) || s.st_ino != e->file || s.st_dev != e->device;
        if (done) trashed(e, at, cap);
    }
    e->program = 0;
    os_unrun(e);
    return done ? 1 : 2;
}

bool os_back(const char *from, const char *to) {
    // Only out of a Trash's files folder, and its note there goes with it.
    const char *name = strrchr(from, '/');
    if (from[0] != '/' || to[0] != '/' || !name || name - from < 6 || strncmp(name - 6, "/files", 6) || !strstr(from, "Trash")) return false;
    if (renameat2(AT_FDCWD, from, AT_FDCWD, to, RENAME_NOREPLACE)) {
        fprintf(stderr, "intra: could not take it out of the Trash: %s\n", strerror(errno));
        return false;
    }
    char note[PATH_BYTES + 32];
    snprintf(note, sizeof note, "%.*s/info/%s.trashinfo", (int)(name - 6 - from), from, name + 1);
    unlink(note);
    return true;
}

FILE *os_read(const char *path) {
    int fd = open(path, O_RDONLY | O_CLOEXEC | O_NONBLOCK);
    struct stat s;
    FILE *f = fd >= 0 && !fstat(fd, &s) && S_ISREG(s.st_mode) ? fdopen(fd, "rb") : NULL;
    if (!f && fd >= 0) close(fd);
    return f;
}

FILE *os_new(const char *path) { return fopen(path, "wbxe"); }
void os_remove(const char *path) { unlink(path); }

bool os_home(char *out, size_t cap) {
    const char *home = getenv("HOME");
    return home && home[0] == '/' && (size_t)snprintf(out, cap, "%s", home) < cap;
}

// As Chromium finds it: XDG_DOWNLOAD_DIR in the desktop's user-dirs.dirs, which begins with $HOME/ or is a path.
bool os_downloads(char *out, size_t cap) {
    char home[PATH_BYTES], list[PATH_BYTES + 32], line[PATH_BYTES + 64];
    if (!os_home(home, sizeof home)) return false;
    const char *config = getenv("XDG_CONFIG_HOME");
    if (config && config[0] == '/') snprintf(list, sizeof list, "%s/user-dirs.dirs", config);
    else snprintf(list, sizeof list, "%s/.config/user-dirs.dirs", home);
    snprintf(out, cap, "%s/Downloads", home);
    FILE *f = fopen(list, "re");
    while (f && fgets(line, sizeof line, f)) {
        static const char key[] = "XDG_DOWNLOAD_DIR=\"";
        char *end = strncmp(line, key, sizeof key - 1) ? NULL : strchr(line + sizeof key - 1, '"');
        if (!end) continue;
        *end = 0;
        const char *to = line + sizeof key - 1;
        // The home folder itself says that there is no such folder.
        if (!strncmp(to, "$HOME/", 6) && to[6]) snprintf(out, cap, "%s/%s", home, to + 6);
        else if (to[0] == '/') snprintf(out, cap, "%s", to);
    }
    if (f) fclose(f);
    for (char *p = out + 1; *p; p++) {
        if (*p != '/') continue;
        *p = 0;
        mkdir(out, 0700);
        *p = '/';
    }
    struct stat s;
    mkdir(out, 0755);
    return !stat(out, &s) && S_ISDIR(s.st_mode);
}
