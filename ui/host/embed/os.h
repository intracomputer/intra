#pragma once
#include <stdbool.h>
#include <stddef.h>
#include <stdio.h>
#include <string.h>

// What host.c asks of the system: os_linux.c, os_windows.c. Paths are UTF-8.
#define PATH_BYTES 4096

// A path from the top, and what parts its folders. Windows starts at a drive or a server and takes either slash; what
// it answers here is written with "/".
static inline bool os_slash(char c) {
#ifdef _WIN32
    if (c == '\\') return true;
#endif
    return c == '/';
}
static inline bool os_absolute(const char *path) {
#ifdef _WIN32
    return (((path[0] | 32) >= 'a' && (path[0] | 32) <= 'z') && path[1] == ':' && os_slash(path[2])) || (os_slash(path[0]) && os_slash(path[1]));
#else
    return os_slash(path[0]);
#endif
}

// Seconds that only go forward.
double os_now(void);
// A name in the folder this library is in, where its fonts are kept beside it.
void os_beside(char *out, size_t cap, const char *name);
// The folder Intra keeps everything in, as the browser's own start says it (`--intra-root=`). Without that switch the
// browser gives the window no hub either, and we look nowhere.
void os_root(char *out, size_t cap);
// As mac/host.m's Fresh: the folder has nothing of the person's. In any doubt it has.
bool os_fresh(const char *root);
// Something the desktop was asked to do, which is not waited for. NULL: it could not be asked, or can't be yet.
typedef struct Errand Errand;
// Opens an https address in the person's own browser.
Errand *os_open(const char *url);
// Our window over the other apps, as far as the desktop lets it: `parent` as os_choose has it, else the one of this program in use last.
void os_front(const char *parent);
// Puts a file or a folder in the desktop's Trash. Never a delete: what can't go there stays.
Errand *os_trash(const char *path);
// 0 while it is not known yet, 1 done, 2 it was not; after 1 and 2 the errand is gone. `at` is where a trashed file is
// now, "" for anything else and where that can't be told.
int os_ran(Errand *errand, char *at, size_t cap);
void os_unrun(Errand *errand);
// Moves what is in the Trash, at `from`, back to `to`, never over what is there.
bool os_back(const char *from, const char *to);

// The desktop's own dialog: files to take, folders to work in, or the one file the browser is to show.
enum { CHOOSE_FILES, CHOOSE_PAGE };
typedef struct Choice Choice;
// Asks for it and waits for nothing. `parent` is the window the desktop keeps it in front of, as the portal names one
// ("x11:<id>", "wayland:<handle>"), or "" (Windows, which takes the window in use). NULL: no dialog can be shown here.
Choice *os_choose(unsigned what, const char *parent);
// 0 while it is open. 1 it is closed, and `paths` (yours to free) has what was chosen, each ended by a NUL, then one more;
// none after Cancel. 2 it failed. After 1 and 2 the choice is gone.
int os_chosen(Choice *choice, char **paths);
void os_unchoose(Choice *choice);

// A file of the person's to read, whole and regular; NULL for anything else.
FILE *os_read(const char *path);
// A new file to write, never over one that is there (errno says EEXIST).
FILE *os_new(const char *path);
// Takes away a file that os_new began.
void os_remove(const char *path);
// The person's home folder, and where what is saved goes, which is made. False when there is none.
bool os_home(char *out, size_t cap);
bool os_downloads(char *out, size_t cap);
// Shows a folder in the desktop's file manager.
Errand *os_show(const char *folder);

// A name in that folder that is there before the person has anything.
static inline bool os_ours(const char *name) {
    static const char *const ours[] = { "plugins", "bin", "hub", "hub.lock", "hub.log", "hub.launched", "trusted" };
    for (size_t i = 0; i < sizeof ours / sizeof *ours; i++)
        if (!strcmp(name, ours[i])) return true;
    return false;
}
