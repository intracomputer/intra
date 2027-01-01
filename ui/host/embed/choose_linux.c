// The desktop's own dialog for files and folders (os.h). It is asked of the file chooser portal, as Chromium and Electron ask
// it. A desktop with no portal, as a bare window manager has none, gets zenity's dialog (GNOME's) or kdialog's (KDE's).
// Nothing here waits: os_chosen is asked again until the person is done.
#define _GNU_SOURCE
#include "os.h"
#include <dbus/dbus.h>
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <spawn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;

#define PORTAL "org.freedesktop.portal.Desktop"
#define PORTAL_PATH "/org/freedesktop/portal/desktop"

struct Choice {
    unsigned what;
    char parent[256];      // the window it stands in front of, as the portal names one, or ""
    DBusConnection *bus;   // the portal's, or NULL when a program is asked
    char at[256];          // the request whose answer is ours
    dbus_uint32_t sent;    // the call's serial, to know its error
    pid_t program;
    int from;              // what the program prints
    char *got;             // paths, each ended by a NUL
    size_t n, room;
};

static bool add(Choice *c, const char *path, size_t len) {
    if (c->n + len + 2 > c->room) {
        size_t room = (c->n + len + 2) * 2;
        char *more = realloc(c->got, room);
        if (!more) return false;
        c->got = more;
        c->room = room;
    }
    memcpy(c->got + c->n, path, len);
    c->n += len;
    c->got[c->n++] = 0;
    c->got[c->n] = 0;
    return true;
}

static int hex(char h) { return h >= '0' && h <= '9' ? h - '0' : h >= 'a' && h <= 'f' ? h - 'a' + 10 : h >= 'A' && h <= 'F' ? h - 'A' + 10 : -1; }

// A file: address as a path, into the list. Anything else was not asked for.
static void add_address(Choice *c, const char *uri) {
    if (strncmp(uri, "file:///", 8)) return;
    char path[PATH_BYTES];
    size_t n = 0;
    for (const char *p = uri + 7; *p && n + 1 < sizeof path; p++) {
        if (*p == '%' && hex(p[1]) >= 0 && hex(p[2]) >= 0) {
            path[n] = (char)(hex(p[1]) * 16 + hex(p[2]));
            if (!path[n++]) return;
            p += 2;
        } else path[n++] = *p;
    }
    add(c, path, n);
}

static void option(DBusMessageIter *all, const char *name, const char *type, int kind, const void *value) {
    DBusMessageIter one, is;
    dbus_message_iter_open_container(all, DBUS_TYPE_DICT_ENTRY, NULL, &one);
    dbus_message_iter_append_basic(&one, DBUS_TYPE_STRING, &name);
    dbus_message_iter_open_container(&one, DBUS_TYPE_VARIANT, type, &is);
    dbus_message_iter_append_basic(&is, kind, value);
    dbus_message_iter_close_container(&one, &is);
    dbus_message_iter_close_container(all, &one);
}

static void bus_close(Choice *c) {
    if (!c->bus) return;
    dbus_connection_close(c->bus);
    dbus_connection_unref(c->bus);
    c->bus = NULL;
}

static bool ask_portal(Choice *c) {
    DBusError e;
    dbus_error_init(&e);
    // One of our own: Chromium reads its own, and would take our answers.
    c->bus = dbus_bus_get_private(DBUS_BUS_SESSION, &e);
    dbus_error_free(&e);
    if (!c->bus) return false;
    dbus_connection_set_exit_on_disconnect(c->bus, FALSE);
    // The request's path is known before it is made, so that no answer is missed.
    static unsigned long count;
    char token[64], sender[96];
    snprintf(token, sizeof token, "intra%ld_%lu", (long)getpid(), ++count);
    const char *me = dbus_bus_get_unique_name(c->bus);
    snprintf(sender, sizeof sender, "%s", me && me[0] == ':' ? me + 1 : "");
    for (char *p = sender; *p; p++)
        if (*p == '.') *p = '_';
    snprintf(c->at, sizeof c->at, PORTAL_PATH "/request/%s/%s", sender, token);
    dbus_bus_add_match(c->bus, "type='signal',interface='org.freedesktop.portal.Request',member='Response'", NULL);
    DBusMessage *call = dbus_message_new_method_call(PORTAL, PORTAL_PATH, "org.freedesktop.portal.FileChooser", "OpenFile");
    if (!call) return false;
    const char *parent = c->parent, *title = c->what == CHOOSE_FILES ? "Attach files" : "Open File";
    DBusMessageIter args, all;
    dbus_message_iter_init_append(call, &args);
    dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &parent);
    dbus_message_iter_append_basic(&args, DBUS_TYPE_STRING, &title);
    dbus_message_iter_open_container(&args, DBUS_TYPE_ARRAY, "{sv}", &all);
    const char *handle = token;
    dbus_bool_t yes = TRUE;
    option(&all, "handle_token", "s", DBUS_TYPE_STRING, &handle);
    if (c->what == CHOOSE_FILES) option(&all, "multiple", "b", DBUS_TYPE_BOOLEAN, &yes);
    dbus_message_iter_close_container(&args, &all);
    bool ok = dbus_connection_send(c->bus, call, &c->sent);
    dbus_message_unref(call);
    dbus_connection_flush(c->bus);
    return ok;
}

// zenity, or else kdialog: each prints what was chosen, a path a line.
static bool ask_program(Choice *c) {
    int out[2];
    if (pipe2(out, O_CLOEXEC)) return false;
    char *zenity[10] = { "zenity", "--file-selection", "--separator=\n" }, *kdialog[10] = { "kdialog" };
    int z = 3, k = 1;
    // X11's id is all that these two can stand in front of.
    char attach[280];
    if (!strncmp(c->parent, "x11:", 4)) {
        snprintf(attach, sizeof attach, "--attach=%s", c->parent + 4);
        zenity[z++] = "--modal";
        zenity[z++] = attach;
        kdialog[k++] = "--attach";
        kdialog[k++] = c->parent + 4;
    }
    if (c->what == CHOOSE_FILES) zenity[z++] = "--multiple";
    kdialog[k++] = "--getopenfilename";
    kdialog[k++] = ".";
    if (c->what == CHOOSE_FILES) { kdialog[k++] = "--multiple"; kdialog[k++] = "--separate-output"; }
    posix_spawn_file_actions_t to;
    posix_spawn_file_actions_init(&to);
    posix_spawn_file_actions_adddup2(&to, out[1], 1);
    bool ok = !posix_spawnp(&c->program, zenity[0], &to, NULL, zenity, environ) ||
              !posix_spawnp(&c->program, kdialog[0], &to, NULL, kdialog, environ);
    posix_spawn_file_actions_destroy(&to);
    close(out[1]);
    if (!ok) { close(out[0]); return false; }
    c->from = out[0];
    fcntl(c->from, F_SETFL, O_NONBLOCK);
    return true;
}

Choice *os_choose(unsigned what, const char *parent) {
    Choice *c = calloc(1, sizeof *c);
    if (!c) return NULL;
    c->what = what;
    snprintf(c->parent, sizeof c->parent, "%s", parent);
    c->from = -1;
    if (ask_portal(c)) return c;
    bus_close(c);
    if (ask_program(c)) return c;
    free(c);
    return NULL;
}

void os_unchoose(Choice *c) {
    if (!c) return;
    bus_close(c);
    if (c->program > 0) {
        kill(c->program, SIGTERM);
        waitpid(c->program, NULL, 0);
    }
    if (c->from >= 0) close(c->from);
    free(c->got);
    free(c);
}

// The portal's answer: how it ended, and `uris` among what it says.
static void take_response(Choice *c, DBusMessage *m, bool *closed, bool *failed) {
    DBusMessageIter args, all;
    dbus_uint32_t how = 2;
    if (!dbus_message_iter_init(m, &args) || dbus_message_iter_get_arg_type(&args) != DBUS_TYPE_UINT32) { *failed = true; return; }
    dbus_message_iter_get_basic(&args, &how);
    *closed = true;
    if (how == 2) *failed = true;  // 1 is the person's Cancel: nothing was chosen.
    if (how || !dbus_message_iter_next(&args) || dbus_message_iter_get_arg_type(&args) != DBUS_TYPE_ARRAY) return;
    for (dbus_message_iter_recurse(&args, &all); dbus_message_iter_get_arg_type(&all) == DBUS_TYPE_DICT_ENTRY; dbus_message_iter_next(&all)) {
        DBusMessageIter one, is, list;
        const char *name = NULL;
        dbus_message_iter_recurse(&all, &one);
        dbus_message_iter_get_basic(&one, &name);
        if (strcmp(name, "uris") || !dbus_message_iter_next(&one)) continue;
        dbus_message_iter_recurse(&one, &is);
        if (dbus_message_iter_get_arg_type(&is) != DBUS_TYPE_ARRAY) continue;
        for (dbus_message_iter_recurse(&is, &list); dbus_message_iter_get_arg_type(&list) == DBUS_TYPE_STRING; dbus_message_iter_next(&list)) {
            const char *uri = NULL;
            dbus_message_iter_get_basic(&list, &uri);
            add_address(c, uri);
        }
    }
}

static int done(Choice *c, char **paths, bool failed) {
    if (!failed && !c->got) failed = !add(c, "", 0);
    if (!failed) { *paths = c->got; c->got = NULL; }
    os_unchoose(c);
    return failed ? 2 : 1;
}

int os_chosen(Choice *c, char **paths) {
    if (c->bus) {
        bool closed = false, failed = false, none = !dbus_connection_read_write(c->bus, 0);
        for (DBusMessage *m; !closed && !failed && (m = dbus_connection_pop_message(c->bus));) {
            if (dbus_message_is_signal(m, "org.freedesktop.portal.Request", "Response") && dbus_message_has_path(m, c->at))
                take_response(c, m, &closed, &failed);
            else if (dbus_message_get_type(m) == DBUS_MESSAGE_TYPE_ERROR && dbus_message_get_reply_serial(m) == c->sent)
                failed = none = true;
            dbus_message_unref(m);
        }
        // No portal, or one with no file chooser: the dialog a program shows.
        if (none) {
            bus_close(c);
            return ask_program(c) ? 0 : done(c, paths, true);
        }
        return closed || failed ? done(c, paths, failed) : 0;
    }
    for (char part[4096];;) {
        ssize_t n = read(c->from, part, sizeof part);
        if (n < 0 && (errno == EAGAIN || errno == EINTR)) return 0;
        if (n <= 0) break;
        // Kept whole, and cut into paths when it ends.
        if (c->n + (size_t)n + 2 > c->room) {
            size_t room = (c->n + (size_t)n + 2) * 2;
            char *more = realloc(c->got, room);
            if (!more) return done(c, paths, true);
            c->got = more;
            c->room = room;
        }
        memcpy(c->got + c->n, part, (size_t)n);
        c->n += (size_t)n;
        c->got[c->n] = c->got[c->n + 1] = 0;
    }
    int how = 0;
    pid_t program = c->program;
    c->program = 0;
    // 1 is the person's Cancel, in both. Where Chromium has reaped it already, what it printed says.
    bool failed = waitpid(program, &how, 0) == program && (!WIFEXITED(how) || WEXITSTATUS(how) > 1);
    for (size_t i = 0; i < c->n; i++)
        if (c->got[i] == '\n') c->got[i] = 0;
    return done(c, paths, failed);
}
