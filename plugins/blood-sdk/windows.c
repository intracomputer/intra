// The Windows half of what the SDK asks the system for. Children are started in a Job Object, so a whole tree ends as one,
// and are spoken to through a socket of ours: threads here carry it to and from the child's pipes. The hub and its programs
// speak over 127.0.0.1, where each side holds the other to the kernel's word and to a secret of this one start
// (hub/blood/trust/WINDOWS.md). What is not ported answers that it did not happen.
// Windows 10: FILE_ID_INFO.
#undef _WIN32_WINNT
#define _WIN32_WINNT 0x0A00
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <bcrypt.h>
#include <winioctl.h>
#include <iphlpapi.h>
#include <tlhelp32.h>
#include <errno.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/// The path or word in UTF-16, to be freed; NULL for one that is not UTF-8.
static WCHAR *widen(const char *from) {
    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, from, -1, NULL, 0);
    WCHAR *out = n > 0 ? malloc((size_t)n * sizeof *out) : NULL;
    if (out && !MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, from, -1, out, n)) {
        free(out);
        out = NULL;
    }
    return out;
}

static void shut(HANDLE *it) {
    if (*it && *it != INVALID_HANDLE_VALUE) CloseHandle(*it);
    *it = NULL;
}

// ---- Children ----

/// What is kept of a child until it is collected. `port` is the read end of the pipe one of Intra's programs tells its
/// port through, `secret` what that one start proves.
struct child {
    DWORD pid;
    HANDLE process, job, stop, port;
    unsigned char secret[32];
    int proves, killed_by;
};
#define CHILDREN 1024
static struct child children[CHILDREN];
static SRWLOCK children_lock = SRWLOCK_INIT;

/// With the lock held.
static struct child *child_of(DWORD pid) {
    for (int i = 0; pid && i < CHILDREN; i++)
        if (children[i].pid == pid) return &children[i];
    return NULL;
}

static void forget(struct child *it) {
    shut(&it->process);
    shut(&it->job);
    shut(&it->stop);
    shut(&it->port);
    SecureZeroMemory(it, sizeof *it);
}

/// One direction of a child's words: a thread of its own carries them between its pipe and our socket, which both
/// directions share.
struct carry {
    SOCKET socket;
    HANDLE pipe;
    volatile LONG *users;
};

static void carried(struct carry *it) {
    shut(&it->pipe);
    if (InterlockedDecrement(it->users) == 0) {
        closesocket(it->socket);
        free((void *)it->users);
    }
    free(it);
}

/// Ours to the child's input, until our end is shut down. What a child no longer reads is read off and dropped.
static DWORD WINAPI carry_in(LPVOID raw) {
    struct carry *it = raw;
    char some[65536];
    for (;;) {
        int n = recv(it->socket, some, sizeof some, 0);
        if (n <= 0) break;
        for (int at = 0; it->pipe && at < n;) {
            DWORD took = 0;
            if (!WriteFile(it->pipe, some + at, (DWORD)(n - at), &took, NULL) || !took) shut(&it->pipe);
            at += (int)took;
        }
    }
    carried(it);
    return 0;
}

/// The child's output to ours, until everybody who holds the pipe has closed it.
static DWORD WINAPI carry_out(LPVOID raw) {
    struct carry *it = raw;
    char some[65536];
    DWORD n = 0;
    int heard = 1;
    while (ReadFile(it->pipe, some, sizeof some, &n, NULL) && n) {
        for (int at = 0; heard && at < (int)n;) {
            int took = send(it->socket, some + at, (int)n - at, 0);
            if (took <= 0) heard = 0;
            else at += took;
        }
    }
    shutdown(it->socket, SD_SEND);
    carried(it);
    return 0;
}

/// A copy of one of Blood's sockets, which lives on when Blood closes its own.
static SOCKET copy_of(uint64_t socket) {
    WSAPROTOCOL_INFOW it;
    if (WSADuplicateSocketW((SOCKET)socket, GetCurrentProcessId(), &it)) return INVALID_SOCKET;
    return WSASocketW(FROM_PROTOCOL_INFO, FROM_PROTOCOL_INFO, FROM_PROTOCOL_INFO, &it, 0, WSA_FLAG_OVERLAPPED | WSA_FLAG_NO_HANDLE_INHERIT);
}

static int carry(LPTHREAD_START_ROUTINE with, SOCKET socket, HANDLE pipe, volatile LONG *users) {
    struct carry *it = malloc(sizeof *it);
    if (!it) return 0;
    *it = (struct carry){socket, pipe, users};
    InterlockedIncrement(users);
    HANDLE thread = CreateThread(NULL, 128 * 1024, with, it, STACK_SIZE_PARAM_IS_A_RESERVATION, NULL);
    if (!thread) {
        InterlockedDecrement(users);
        free(it);
        return 0;
    }
    CloseHandle(thread);
    return 1;
}

/// A pipe of which the child gets `theirs`, inheritable, and we keep `ours`, which is not.
static int pipe_to_child(HANDLE *ours, HANDLE *theirs, int child_reads) {
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    HANDLE read = NULL, write = NULL;
    if (!CreatePipe(&read, &write, &inherit, 65536)) return 0;
    *ours = child_reads ? write : read;
    *theirs = child_reads ? read : write;
    return SetHandleInformation(*ours, HANDLE_FLAG_INHERIT, 0);
}

static HANDLE open_for_child(const WCHAR *path, DWORD access, DWORD how) {
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    return CreateFileW(path, access, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, &inherit, how, FILE_ATTRIBUTE_NORMAL, NULL);
}

/// One argument as the C runtime of the program reads it back (CommandLineToArgvW's rules).
static void quote(WCHAR **at, const WCHAR *arg) {
    WCHAR *out = *at;
    int plain = *arg && !wcspbrk(arg, L" \t\n\v\"");
    if (plain) {
        while (*arg) *out++ = *arg++;
    } else {
        *out++ = L'"';
        for (;;) {
            size_t slashes = 0;
            while (*arg == L'\\') arg++, slashes++;
            if (!*arg) slashes *= 2;
            else if (*arg == L'"') slashes = slashes * 2 + 1;
            while (slashes--) *out++ = L'\\';
            if (!*arg) break;
            *out++ = *arg++;
        }
        *out++ = L'"';
    }
    *at = out;
}

/// The command line of `argv`, to be freed.
static WCHAR *command_line(char *const argv[]) {
    size_t room = 1;
    for (int i = 0; argv[i]; i++) room += 2 * strlen(argv[i]) + 3;
    WCHAR *line = malloc(room * sizeof *line), *at = line;
    if (!line) return NULL;
    for (int i = 0; argv[i]; i++) {
        WCHAR *arg = widen(argv[i]);
        if (!arg) {
            free(line);
            return NULL;
        }
        if (i) *at++ = L' ';
        quote(&at, arg);
        free(arg);
    }
    *at = 0;
    return line;
}

/// Windows takes names in any case, and wants them in order.
static size_t name_of(const WCHAR *one) {
    const WCHAR *equals = wcschr(one + 1, L'=');
    return equals ? (size_t)(equals - one) : wcslen(one);
}

static int by_name(const void *a, const void *b) {
    const WCHAR *const *one = a, *const *other = b;
    int order = CompareStringOrdinal(one[0], (int)name_of(one[0]), other[0], (int)name_of(other[0]), TRUE) - CSTR_EQUAL;
    // The same name: in the order they were given, so the last one counts.
    return order ? order : (one[1] < other[1] ? -1 : 1);
}

/// The environment block of `envp` and `more`, the last of a name counting; to be freed. Whatever `envp` leaves out, SystemRoot is
/// in it: without it Windows gives a program no socket.
static WCHAR *environment(char *const envp[], const WCHAR *more) {
    int n = 0;
    while (envp[n]) n++;
    // Pairs of the text and its place in the order given.
    const WCHAR **all = calloc(2 * (size_t)(n + 2), sizeof *all);
    WCHAR windows[MAX_PATH + 16] = L"SystemRoot=";
    WCHAR **owned = calloc((size_t)n + 1, sizeof *owned), *block = NULL;
    size_t room = 2, held = 0;
    if (!all || !owned) goto out;
    if (GetSystemWindowsDirectoryW(windows + 11, MAX_PATH)) {
        all[0] = windows;
        all[1] = (const WCHAR *)(uintptr_t)1;
        room += wcslen(windows) + 1;
        held = 1;
    }
    for (int i = 0; i < n; i++) {
        if (!(owned[i] = widen(envp[i]))) goto out;
        all[2 * held] = owned[i];
        all[2 * held + 1] = (const WCHAR *)(uintptr_t)(held + 1);
        room += wcslen(owned[i]) + 1;
        held++;
    }
    if (more) {
        all[2 * held] = more;
        all[2 * held + 1] = (const WCHAR *)(uintptr_t)(held + 1);
        room += wcslen(more) + 1;
        held++;
    }
    qsort(all, held, 2 * sizeof *all, by_name);
    if (!(block = malloc(room * sizeof *block))) goto out;
    WCHAR *at = block;
    for (size_t i = 0; i < held; i++) {
        const WCHAR *one = all[2 * i];
        if (i + 1 < held && CompareStringOrdinal(one, (int)name_of(one), all[2 * i + 2], (int)name_of(all[2 * i + 2]), TRUE) == CSTR_EQUAL) continue;
        size_t length = wcslen(one) + 1;
        memcpy(at, one, length * sizeof *at);
        at += length;
    }
    if (at == block) *at++ = 0;
    *at = 0;
out:
    for (int i = 0; owned && i < n; i++) free(owned[i]);
    free(owned);
    free(all);
    return block;
}

/// A batch file is run by cmd.exe, which reads our arguments as commands: never started (BatBadBut).
static int is_batch(const WCHAR *path) {
    size_t n = wcslen(path);
    while (n && (path[n - 1] == L' ' || path[n - 1] == L'.')) n--;
    return n >= 4 && (_wcsnicmp(path + n - 4, L".cmd", 4) == 0 || _wcsnicmp(path + n - 4, L".bat", 4) == 0);
}

/// One of Intra's programs: it is given a secret, tells its port, and is asked to stop by an event.
enum { PROVES = 1, STANDS_ALONE = 2 };

static int ends_with(const WCHAR *path, const WCHAR *end) {
    size_t n = wcslen(path), m = wcslen(end);
    return n >= m && _wcsicmp(path + n - m, end) == 0;
}

static int is_file(const WCHAR *path) {
    DWORD it = GetFileAttributesW(path);
    return it != INVALID_FILE_ATTRIBUTES && !(it & FILE_ATTRIBUTE_DIRECTORY);
}

/// A name with no folder, looked for in the child's own PATH, in its full folders alone, as an .exe and then as a shim
/// (`.cmd`, which is unwrapped and never run): never in the folder the hub or the child is in. NULL when it is not there;
/// to be freed.
static WCHAR *found_on_path(const WCHAR *name, char *const envp[]) {
    const char *places = NULL;
    for (int i = 0; envp[i]; i++)
        if (_strnicmp(envp[i], "PATH=", 5) == 0) places = envp[i] + 5;
    WCHAR *all = places ? widen(places) : NULL, *out = NULL, *rest = NULL;
    for (WCHAR *one = all ? wcstok_s(all, L";", &rest) : NULL; !out && one; one = wcstok_s(NULL, L";", &rest)) {
        // "C:\..." alone: a relative one, "C:bin" too, would be a folder of whoever's choosing.
        if (!one[0] || one[1] != L':' || (one[2] != L'\\' && one[2] != L'/')) continue;
        static const WCHAR *kinds[] = {L".exe", L".cmd"};
        for (int k = 0; !out && k < (wcschr(name, L'.') ? 1 : 2); k++) {
            WCHAR full[4096];
            if (swprintf(full, 4096, L"%ls\\%ls%ls", one, name, wcschr(name, L'.') ? L"" : kinds[k]) > 0 && is_file(full)) out = _wcsdup(full);
        }
    }
    free(all);
    return out;
}

/// This process's environment in UTF-8, each `NAME=value` ending in a NUL, written when it fits `room`: how long it is.
int intra_win_environment(unsigned char *out, int room) {
    WCHAR *block = GetEnvironmentStringsW();
    if (!block) return 0;
    size_t all = 0;
    while (block[all]) all += wcslen(block + all) + 1;
    int length = WideCharToMultiByte(CP_UTF8, 0, block, (int)all, NULL, 0, NULL, NULL);
    if (length > 0 && length <= room) WideCharToMultiByte(CP_UTF8, 0, block, (int)all, (char *)out, room, NULL, NULL);
    FreeEnvironmentStringsW(block);
    return length;
}

/// `name` on this process's PATH as a child's is looked for, in UTF-8: its length, or 0.
int intra_win_tool(const char *name, unsigned char *out, int room) {
    WCHAR path[32768], *wanted = widen(name), *found = NULL;
    DWORD n = GetEnvironmentVariableW(L"PATH", path, 32768);
    char places[5 + 3 * 32768] = "PATH=";
    int length = 0;
    if (wanted && n && n < 32768 && WideCharToMultiByte(CP_UTF8, 0, path, -1, places + 5, sizeof places - 5, NULL, NULL)) {
        char *const env[] = {places, NULL};
        found = found_on_path(wanted, env);
    }
    if (found) {
        int made = WideCharToMultiByte(CP_UTF8, 0, found, -1, (char *)out, room, NULL, NULL);
        if (made > 0) length = made - 1;
    }
    free(found);
    free(wanted);
    return length;
}

static int narrowed(const WCHAR *from, unsigned char *out, int room) {
    int made = WideCharToMultiByte(CP_UTF8, 0, from, -1, (char *)out, room, NULL, NULL);
    return made > 0 ? made - 1 : 0;
}

/// A program of the system's own, as `tar.exe`, in UTF-8: its length, or 0.
int intra_win_system(const char *name, unsigned char *out, int room) {
    WCHAR path[MAX_PATH + 64], *wanted = widen(name);
    UINT n = GetSystemDirectoryW(path, MAX_PATH);
    int length = 0;
    if (wanted && n && n < MAX_PATH && swprintf(path + n, 64, L"\\%ls", wanted) > 0) length = narrowed(path, out, room);
    free(wanted);
    return length;
}

// ---- What an installer asks of the disk ----

/// The SHA-256 of a file, 32 bytes. 1 when it was read to its end.
int intra_win_sha256(const char *path, unsigned char *out) {
    WCHAR *wide = widen(path);
    HANDLE it = wide ? CreateFileW(wide, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_FLAG_SEQUENTIAL_SCAN, NULL) : INVALID_HANDLE_VALUE;
    free(wide);
    if (it == INVALID_HANDLE_VALUE) return 0;
    BCRYPT_HASH_HANDLE hash = NULL;
    unsigned char part[65536];
    DWORD n = 0;
    int ok = BCryptCreateHash(BCRYPT_SHA256_ALG_HANDLE, &hash, NULL, 0, NULL, 0, 0) >= 0;
    while (ok) {
        if (!ReadFile(it, part, sizeof part, &n, NULL)) ok = 0;
        else if (!n) break;
        else ok = BCryptHashData(hash, part, n, 0) >= 0;
    }
    ok = ok && BCryptFinishHash(hash, out, 32, 0) >= 0;
    if (hash) BCryptDestroyHash(hash);
    CloseHandle(it);
    return ok;
}

/// What is at a path: 0 nothing, 1 a file, 2 a folder, 3 a junction, 4 anything else, or what can't be asked.
int intra_win_place(const char *path) {
    WCHAR *wide = widen(path);
    WIN32_FIND_DATAW found;
    int what = 4;
    if (wide) {
        DWORD it = GetFileAttributesW(wide);
        if (it == INVALID_FILE_ATTRIBUTES) {
            DWORD why = GetLastError();
            if (why == ERROR_FILE_NOT_FOUND || why == ERROR_PATH_NOT_FOUND) what = 0;
        } else if (!(it & FILE_ATTRIBUTE_REPARSE_POINT)) {
            what = it & FILE_ATTRIBUTE_DIRECTORY ? 2 : 1;
        } else {
            HANDLE search = FindFirstFileW(wide, &found);
            if (search != INVALID_HANDLE_VALUE) {
                if (found.dwReserved0 == IO_REPARSE_TAG_MOUNT_POINT) what = 3;
                FindClose(search);
            }
        }
    }
    free(wide);
    return what;
}

/// A junction's reparse data, as ntifs.h has it. `words` holds both names.
struct junction {
    DWORD tag;
    WORD length, reserved, target_at, target_length, shown_at, shown_length;
    WCHAR words[MAXIMUM_REPARSE_DATA_BUFFER_SIZE / 2];
};

static HANDLE open_folder_itself(const WCHAR *path, DWORD access) {
    return CreateFileW(path, access, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING,
                       FILE_FLAG_OPEN_REPARSE_POINT | FILE_FLAG_BACKUP_SEMANTICS, NULL);
}

/// Makes the junction `link`, which leads to the folder `target`; with `fresh` 0 it turns one that is there to lead there,
/// in place, so that it is never missing. A fresh one is made beside its place and renamed into it, so that a cut leaves no
/// empty folder there, and is never made over anything. 1 when done.
int intra_win_junction(const char *target, const char *link, int fresh) {
    WCHAR *to = widen(target), *at = widen(link), full[4096], *beside = NULL;
    static const WCHAR lead[] = L"\\??\\";
    int ok = 0, made = 0;
    DWORD n = to ? GetFullPathNameW(to, 4096, full, NULL) : 0, back = 0;
    struct junction *data = calloc(1, sizeof *data);
    if (fresh && at) {
        size_t room = wcslen(at) + 16;
        if ((beside = malloc(room * sizeof *beside))) swprintf(beside, room, L"%ls.intra-new", at);
    }
    if (at && data && n && n < 4000) {
        // What a cut left there is an empty folder or a junction, which is all this takes away.
        if (beside) RemoveDirectoryW(beside), made = CreateDirectoryW(beside, NULL);
        HANDLE it = made ? open_folder_itself(beside, GENERIC_WRITE)
                  : !fresh && intra_win_place(link) == 3 ? open_folder_itself(at, GENERIC_WRITE) : INVALID_HANDLE_VALUE;
        if (it != INVALID_HANDLE_VALUE) {
            data->tag = IO_REPARSE_TAG_MOUNT_POINT;
            data->target_length = (WORD)((4 + n) * sizeof(WCHAR));
            data->shown_at = (WORD)(data->target_length + sizeof(WCHAR));
            data->shown_length = (WORD)(n * sizeof(WCHAR));
            memcpy(data->words, lead, 4 * sizeof(WCHAR));
            memcpy(data->words + 4, full, n * sizeof(WCHAR));
            memcpy(data->words + data->shown_at / sizeof(WCHAR), full, n * sizeof(WCHAR));
            data->length = (WORD)(8 + data->shown_at + data->shown_length + sizeof(WCHAR));
            ok = DeviceIoControl(it, FSCTL_SET_REPARSE_POINT, data, 8 + data->length, NULL, 0, &back, NULL) != 0;
            CloseHandle(it);
        }
        if (made) {
            ok = ok && MoveFileW(beside, at);
            if (!ok) RemoveDirectoryW(beside);
        }
    }
    free(beside);
    free(data);
    free(to);
    free(at);
    return ok;
}

/// Where a junction leads, with `/` between its folders, in UTF-8: its length, or 0 for what is no junction.
int intra_win_junction_target(const char *link, unsigned char *out, int room) {
    WCHAR *at = widen(link);
    HANDLE it = at ? open_folder_itself(at, 0) : INVALID_HANDLE_VALUE;
    struct junction *data = calloc(1, sizeof *data);
    DWORD back = 0;
    int length = 0;
    if (data && it != INVALID_HANDLE_VALUE && DeviceIoControl(it, FSCTL_GET_REPARSE_POINT, NULL, 0, data, sizeof *data - sizeof(WCHAR), &back, NULL)
        && data->tag == IO_REPARSE_TAG_MOUNT_POINT) {
        WCHAR *to = data->words + data->target_at / sizeof(WCHAR);
        to[data->target_length / sizeof(WCHAR)] = 0;
        if (wcsncmp(to, L"\\??\\", 4) == 0) to += 4;
        for (WCHAR *one = to; *one; one++)
            if (*one == L'\\') *one = L'/';
        length = narrowed(to, out, room);
    }
    if (it != INVALID_HANDLE_VALUE) CloseHandle(it);
    free(data);
    free(at);
    return length;
}

/// Takes a junction away, never what it leads to. 1 when done.
int intra_win_remove_junction(const char *link) {
    WCHAR *at = widen(link);
    int ok = at && intra_win_place(link) == 3 && RemoveDirectoryW(at);
    free(at);
    return ok;
}

/// 1 when no program runs from a file or has it open: it can be had for writing, shared with nobody.
int intra_win_is_free(const char *path) {
    WCHAR *wide = widen(path);
    HANDLE it = wide ? CreateFileW(wide, GENERIC_WRITE, 0, NULL, OPEN_EXISTING, 0, NULL) : INVALID_HANDLE_VALUE;
    free(wide);
    if (it == INVALID_HANDLE_VALUE) return 0;
    CloseHandle(it);
    return 1;
}

/// What a shim starts: `file` is the program, and `lead` the words that go before ours, "" or ending in a space. A shim is
/// what npm writes beside a CLI, `"%_prog%" <flags> "%dp0%\cli.js" %*`: the program it names is started itself, so that
/// cmd.exe never reads our words. 1 when it is one; `file` then points to a new string.
static int unwrap_shim(WCHAR **file, WCHAR **lead, char *const envp[]) {
    HANDLE it = CreateFileW(*file, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);
    if (it == INVALID_HANDLE_VALUE) return 0;
    char raw[16385];
    DWORD n = 0;
    BOOL read = ReadFile(it, raw, sizeof raw - 1, &n, NULL);
    CloseHandle(it);
    if (!read || n >= sizeof raw - 1) return 0;
    raw[n] = 0;
    WCHAR *text = widen(raw), *folder = _wcsdup(*file), *target = NULL, *program = NULL, *words = NULL;
    WCHAR *tail = NULL, *next = text;
    while (next && (next = wcsstr(next, L"%*"))) tail = next, next += 2;
    int ok = 0;
    if (!text || !folder || !tail) goto out;
    *wcsrchr(folder, L'\\') = 0;
    WCHAR *line = tail;
    while (line > text && line[-1] != L'\n') line--;
    *tail = 0;
    // The last path in the shim's own folder that the line names.
    WCHAR *quoted = NULL;
    size_t skip = 0;
    for (WCHAR *at = line; (at = wcschr(at, L'"')); at++) {
        if (_wcsnicmp(at + 1, L"%dp0%", 5) == 0) quoted = at, skip = 6;
        else if (_wcsnicmp(at + 1, L"%~dp0", 5) == 0) quoted = at, skip = 6;
    }
    WCHAR *end = quoted ? wcschr(quoted + 1, L'"') : NULL;
    if (!end) goto out;
    *end = 0;
    const WCHAR *rest = quoted + skip;
    while (*rest == L'\\') rest++;
    size_t room = wcslen(folder) + wcslen(rest) + 2;
    if (!(target = malloc(room * sizeof *target))) goto out;
    swprintf(target, room, L"%ls\\%ls", folder, rest);
    if (wcschr(rest, L'%') || !is_file(target)) goto out;
    if (ends_with(target, L".exe")) {
        program = target, target = NULL;
        words = _wcsdup(L"");
    } else if (ends_with(target, L".js") || ends_with(target, L".cjs") || ends_with(target, L".mjs")) {
        // The node beside the shim, else the one on PATH.
        WCHAR beside[4096];
        program = swprintf(beside, 4096, L"%ls\\node.exe", folder) > 0 && is_file(beside) ? _wcsdup(beside) : found_on_path(L"node", envp);
        if (program && !ends_with(program, L".exe")) goto out;
        // The flags the shim gives node, which stand between "%_prog%" and the script.
        WCHAR *flags = wcsstr(line, L"\"%_prog%\"");
        flags = flags && flags < quoted ? flags + 9 : quoted;
        *quoted = 0;
        if (wcschr(flags, L'"') || wcschr(flags, L'%')) goto out;
        while (*flags == L' ') flags++;
        room = wcslen(flags) + wcslen(target) * 2 + 8;
        if (!(words = malloc(room * sizeof *words))) goto out;
        WCHAR *at = words + swprintf(words, room, L"%ls%ls", flags, *flags && flags[wcslen(flags) - 1] != L' ' ? L" " : L"");
        quote(&at, target);
        *at++ = L' ';
        *at = 0;
    } else goto out;
    ok = program && words;
out:
    if (ok) {
        free(*file);
        *file = program;
        *lead = words;
    } else {
        free(program);
        free(words);
    }
    free(target);
    free(folder);
    free(text);
    return ok;
}

/// The command line of `file` with `lead` and then our words after the first.
static WCHAR *unwrapped_line(const WCHAR *file, const WCHAR *lead, const WCHAR *line, const char *first) {
    // Our own command line, without the word the program was asked for by.
    WCHAR *name = widen(first), *after = NULL, *out = NULL;
    if (name) {
        WCHAR *scratch = malloc((2 * wcslen(name) + 4) * sizeof *scratch), *at = scratch;
        if (scratch) {
            quote(&at, name);
            after = (WCHAR *)line + (at - scratch);
            free(scratch);
        }
    }
    if (after) {
        while (*after == L' ') after++;
        size_t room = 2 * wcslen(file) + wcslen(lead) + wcslen(after) + 8;
        if ((out = malloc(room * sizeof *out))) {
            WCHAR *at = out;
            quote(&at, file);
            swprintf(at, room - (size_t)(at - out), L" %ls%ls", lead, after);
        }
    }
    free(name);
    return out;
}

static HANDLE volatile ours_all;

/// The job every child of this process is in; NULL when the system makes none.
static HANDLE our_job(void) {
    if (!ours_all) {
        HANDLE made = CreateJobObjectW(NULL, NULL);
        if (made && InterlockedCompareExchangePointer((PVOID volatile *)&ours_all, made, NULL)) CloseHandle(made);
    }
    return ours_all;
}

/// Starts `path`; a name alone is looked for on the child's PATH. `io`: a socket of ours that carries its input and output; `errors`: one
/// for its stderr, `io` itself for the same pipe as its output, or 0 for the file `log`, appended to, or nothing when
/// that is empty. A child that stands alone takes no socket, its output goes to `log`, and nothing ends it with us.
/// 0, or the errno.
int intra_win_spawn(int *pid, const char *path, char *const argv[], char *const envp[], const char *cwd, const char *log,
                    uint64_t io, uint64_t errors, int how) {
    int code = ENOMEM, alone = how & STANDS_ALONE, proves = how & PROVES;
    HANDLE in_ours = NULL, out_ours = NULL, err_ours = NULL, secret_ours = NULL, port_ours = NULL, stop = NULL;
    // What the child gets: 0 to 2, then the secret, the port and the stop event.
    HANDLE theirs[6] = {0};
    SOCKET words = INVALID_SOCKET, errs = INVALID_SOCKET;
    STARTUPINFOEXW start = {0};
    PROCESS_INFORMATION made = {0};
    WCHAR *file = widen(path), *full = NULL, *folder = cwd[0] ? widen(cwd) : NULL, *where = log[0] ? widen(log) : NULL;
    WCHAR *line = command_line(argv), *block = NULL, ours[128] = L"";
    HANDLE job = NULL;
    unsigned char secret[32] = {0};
    int listed = 0;
    if (!file || !line || (cwd[0] && !folder) || (log[0] && !where)) goto out;
    if (!wcspbrk(file, L"/\\:")) {
        code = ENOENT;
        WCHAR *found = found_on_path(file, envp);
        if (!found) goto out;
        free(file);
        file = found;
        code = ENOMEM;
    } else if ((file[0] == L'/' || file[0] == L'\\') && file[1] != L'/' && file[1] != L'\\') {
        // "\usr\bin\..." is on whatever drive is current, where any user of the PC may make that folder.
        code = ENOENT;
        goto out;
    }
    DWORD room = GetFullPathNameW(file, 0, NULL, NULL);
    if (!room || !(full = malloc(room * sizeof *full)) || !GetFullPathNameW(file, room, full, NULL)) goto out;
    code = EINVAL;
    if (is_batch(full)) {
        // Never run: what it would start is started instead, and one that is no shim is refused.
        WCHAR *lead = NULL, *again = NULL;
        if (!unwrap_shim(&full, &lead, envp)) goto out;
        again = unwrapped_line(full, lead, line, argv[0]);
        free(lead);
        if (!again) goto out;
        free(line);
        line = again;
        if (is_batch(full)) goto out;
    }
    code = EMFILE;
    if (alone) {
        theirs[0] = open_for_child(L"NUL", GENERIC_READ, OPEN_EXISTING);
        theirs[1] = open_for_child(where ? where : L"NUL", where ? FILE_APPEND_DATA : GENERIC_WRITE, where ? OPEN_ALWAYS : OPEN_EXISTING);
        theirs[2] = theirs[1];
    } else {
        if (!pipe_to_child(&in_ours, &theirs[0], 1) || !pipe_to_child(&out_ours, &theirs[1], 0)) goto out;
        if (errors == io) theirs[2] = theirs[1];
        else if (errors) {
            if (!pipe_to_child(&err_ours, &theirs[2], 0)) goto out;
        } else theirs[2] = open_for_child(where ? where : L"NUL", where ? FILE_APPEND_DATA : GENERIC_WRITE, where ? OPEN_ALWAYS : OPEN_EXISTING);
    }
    for (int i = 0; i < 3; i++)
        if (!theirs[i] || theirs[i] == INVALID_HANDLE_VALUE) goto out;
    if (proves) {
        SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
        DWORD wrote = 0;
        if (BCryptGenRandom(NULL, secret, sizeof secret, BCRYPT_USE_SYSTEM_PREFERRED_RNG)) goto out;
        if (!pipe_to_child(&secret_ours, &theirs[3], 1) || !pipe_to_child(&port_ours, &theirs[4], 0)) goto out;
        if (!WriteFile(secret_ours, secret, sizeof secret, &wrote, NULL) || wrote != sizeof secret) goto out;
        shut(&secret_ours);
        if (!(stop = CreateEventW(&inherit, TRUE, FALSE, NULL))) goto out;
        theirs[5] = stop;
        swprintf(ours, 128, L"INTRA_WIN=%llu,%llu,%llu", (unsigned long long)(uintptr_t)theirs[3],
                 (unsigned long long)(uintptr_t)theirs[4], (unsigned long long)(uintptr_t)stop);
    }
    code = ENOMEM;
    if (!(block = environment(envp, proves ? ours : NULL))) goto out;
    // Those and no other handle of ours, whatever else is inheritable.
    HANDLE list[6];
    for (int i = 0; i < 6; i++) {
        int again = 0;
        for (int j = 0; j < listed; j++) again |= list[j] == theirs[i];
        if (theirs[i] && !again) list[listed++] = theirs[i];
    }
    SIZE_T size = 0;
    InitializeProcThreadAttributeList(NULL, 1, 0, &size);
    if (!(start.lpAttributeList = malloc(size)) || !InitializeProcThreadAttributeList(start.lpAttributeList, 1, 0, &size)) goto out;
    if (!UpdateProcThreadAttribute(start.lpAttributeList, 0, PROC_THREAD_ATTRIBUTE_HANDLE_LIST, list, (SIZE_T)listed * sizeof *list, NULL, NULL)) goto out;
    start.StartupInfo.cb = sizeof start;
    start.StartupInfo.dwFlags = STARTF_USESTDHANDLES;
    start.StartupInfo.hStdInput = theirs[0];
    start.StartupInfo.hStdOutput = theirs[1];
    start.StartupInfo.hStdError = theirs[2];
    // One job for all of them, with no limits, before the child's own: what a child left behind is still found in it.
    if (!alone && !our_job()) goto out;
    if (!alone) {
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits = {0};
        limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        if (!(job = CreateJobObjectW(NULL, NULL)) || !SetInformationJobObject(job, JobObjectExtendedLimitInformation, &limits, sizeof limits)) goto out;
    }
    code = ENOENT;
    // Suspended until it is in its job, so nothing it starts is outside.
    if (!CreateProcessW(full, line, NULL, NULL, TRUE,
                        CREATE_SUSPENDED | CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP | CREATE_UNICODE_ENVIRONMENT | EXTENDED_STARTUPINFO_PRESENT,
                        block, folder, &start.StartupInfo, &made)) {
        DWORD why = GetLastError();
        code = why == ERROR_ACCESS_DENIED ? EACCES : why == ERROR_FILE_NOT_FOUND || why == ERROR_PATH_NOT_FOUND ? ENOENT : ENOEXEC;
        goto out;
    }
    code = ECHILD;
    if (job && (!AssignProcessToJobObject(our_job(), made.hProcess) || !AssignProcessToJobObject(job, made.hProcess))) goto out;
    if (!alone) {
        AcquireSRWLockExclusive(&children_lock);
        struct child *it = NULL;
        for (int i = 0; !it && i < CHILDREN; i++)
            if (!children[i].pid) it = &children[i];
        if (it) {
            *it = (struct child){made.dwProcessId, made.hProcess, job, stop, port_ours, {0}, proves, 0};
            memcpy(it->secret, secret, sizeof secret);
        }
        ReleaseSRWLockExclusive(&children_lock);
        if (!it) {
            code = EMFILE;
            goto out;
        }
        volatile LONG *users = calloc(1, sizeof *users);
        if (users) {
            // One more until every thread has started, so none closes the socket under the next.
            *users = 1;
            words = copy_of(io);
            if (words != INVALID_SOCKET && carry(carry_in, words, in_ours, users)) in_ours = NULL;
            if (words != INVALID_SOCKET && carry(carry_out, words, out_ours, users)) out_ours = NULL;
            if (InterlockedDecrement(users) == 0) {
                if (words != INVALID_SOCKET) closesocket(words);
                free((void *)users);
            }
        }
        if (errors && errors != io) {
            volatile LONG *alone_user = calloc(1, sizeof *alone_user);
            if (alone_user && (errs = copy_of(errors)) != INVALID_SOCKET && carry(carry_out, errs, err_ours, alone_user)) err_ours = NULL;
        }
    }
    ResumeThread(made.hThread);
    *pid = (int)made.dwProcessId;
    code = 0;
out:
    if (code && made.hProcess) TerminateProcess(made.hProcess, 127);
    // What the table holds now is closed when the child is collected.
    int kept = !code && !alone;
    if (!kept) {
        shut(&made.hProcess);
        shut(&job);
        shut(&port_ours);
    }
    shut(&made.hThread);
    if (theirs[2] == theirs[1]) theirs[2] = NULL;
    for (int i = 0; i < 5; i++) shut(&theirs[i]);
    if (!kept) shut(&stop);
    shut(&in_ours);
    shut(&out_ours);
    shut(&err_ours);
    shut(&secret_ours);
    if (start.lpAttributeList) free(start.lpAttributeList);
    SecureZeroMemory(secret, sizeof secret);
    free(file);
    free(full);
    free(folder);
    free(where);
    free(line);
    free(block);
    return code;
}

static int alive_in(HANDLE job) {
    JOBOBJECT_BASIC_ACCOUNTING_INFORMATION it = {0};
    return QueryInformationJobObject(job, JobObjectBasicAccountingInformation, &it, sizeof it, NULL) && it.ActiveProcesses > 0;
}

/// Signals the child and all it started. 0 asks; 2 and 15 ask one of Intra's programs to stop, and end anything else,
/// which has no other way to be asked; 9 ends them all. 1: somebody was there.
int intra_signal_group(int leader, int number) {
    int there = 0;
    AcquireSRWLockExclusive(&children_lock);
    struct child *it = child_of((DWORD)leader);
    if (it && alive_in(it->job)) {
        there = 1;
        if ((number == 2 || number == 15) && it->stop && WaitForSingleObject(it->process, 0) == WAIT_TIMEOUT) SetEvent(it->stop);
        else if (number) {
            if (WaitForSingleObject(it->process, 0) == WAIT_TIMEOUT) it->killed_by = number;
            TerminateJobObject(it->job, 128 + (UINT)number);
        }
    }
    ReleaseSRWLockExclusive(&children_lock);
    return there;
}

/// The process of a child that is still ours, to be closed; NULL for none.
static HANDLE process_of(int pid) {
    HANDLE out = NULL;
    AcquireSRWLockShared(&children_lock);
    struct child *it = child_of((DWORD)pid);
    if (it) DuplicateHandle(GetCurrentProcess(), it->process, GetCurrentProcess(), &out, 0, FALSE, DUPLICATE_SAME_ACCESS);
    ReleaseSRWLockShared(&children_lock);
    return out;
}

/// The child's end, as the Mac tells it: its exit code in the second byte, or the signal that ended it in the first. With
/// options 1 (WNOHANG) it does not wait.
int waitpid(int pid, int *status, int options) {
    HANDLE process = process_of(pid);
    if (!process) {
        errno = ECHILD;
        return -1;
    }
    DWORD waited = WaitForSingleObject(process, options & 1 ? 0 : INFINITE), code = 0;
    GetExitCodeProcess(process, &code);
    CloseHandle(process);
    if (waited != WAIT_OBJECT_0) return 0;
    AcquireSRWLockExclusive(&children_lock);
    struct child *it = child_of((DWORD)pid);
    if (it) {
        *status = it->killed_by ? it->killed_by : (int)(code > 255 ? 255 : code) << 8;
        // What it started and left goes on, as on the Mac: whoever wants it ended signals first.
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION none = {0};
        SetInformationJobObject(it->job, JobObjectExtendedLimitInformation, &none, sizeof none);
        forget(it);
    }
    ReleaseSRWLockExclusive(&children_lock);
    return pid;
}

/// Whether the child has ended, leaving it to be collected: `info`'s si_code, where the Mac and Linux have it, is 1
/// (exited) when it has.
int waitid(int kind, unsigned id, void *info, int options) {
    (void)kind;
    HANDLE process = process_of((int)id);
    if (!process) {
        errno = ECHILD;
        return -1;
    }
    DWORD waited = WaitForSingleObject(process, options & 1 ? 0 : INFINITE);
    CloseHandle(process);
    if (waited == WAIT_OBJECT_0) ((int32_t *)info)[2] = 1;
    return 0;
}

/// Signal 0 alone, which only asks whether the process runs: 0 when it does.
int kill(int pid, int number) {
    if (number != 0 || pid <= 0) {
        errno = ENOSYS;
        return -1;
    }
    HANDLE it = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | SYNCHRONIZE, FALSE, (DWORD)pid);
    int runs = it && WaitForSingleObject(it, 0) == WAIT_TIMEOUT;
    if (it) CloseHandle(it);
    if (runs) return 0;
    errno = ESRCH;
    return -1;
}

/// The port one of Intra's programs says it listens on; 0 while it has not, -1 when it never will.
int intra_win_port(int pid) {
    int port = 0;
    AcquireSRWLockExclusive(&children_lock);
    struct child *it = child_of((DWORD)pid);
    if (!it || !it->port) port = -1;
    else {
        DWORD waiting = 0, got = 0;
        uint16_t said = 0;
        if (!PeekNamedPipe(it->port, NULL, 0, NULL, &waiting, NULL)) port = -1;
        else if (waiting >= sizeof said) {
            port = ReadFile(it->port, &said, sizeof said, &got, NULL) && got == sizeof said && said ? said : -1;
            shut(&it->port);
        }
    }
    ReleaseSRWLockExclusive(&children_lock);
    return port;
}

// ---- A program's own end ----

/// What the program was given by the hub that started it, taken once.
static struct {
    unsigned char secret[32];
    HANDLE port, stop, parent;
    DWORD parent_pid;
    int proves;
} given;
static INIT_ONCE given_once = INIT_ONCE_STATIC_INIT;

static uint64_t started_at(HANDLE process) {
    FILETIME made, ended, kernel, user;
    if (!GetProcessTimes(process, &made, &ended, &kernel, &user)) return UINT64_MAX;
    return (uint64_t)made.dwHighDateTime << 32 | made.dwLowDateTime;
}

/// The process that started this one, held open so its id is nobody else's. None when the id is one of a process
/// younger than this one: the parent is gone and its id was given again.
static void find_parent(void) {
    HANDLE all = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
    PROCESSENTRY32W one = {.dwSize = sizeof one};
    DWORD me = GetCurrentProcessId();
    for (BOOL more = all != INVALID_HANDLE_VALUE && Process32FirstW(all, &one); more; more = Process32NextW(all, &one)) {
        if (one.th32ProcessID != me) continue;
        HANDLE parent = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | SYNCHRONIZE, FALSE, one.th32ParentProcessID);
        if (parent && started_at(parent) <= started_at(GetCurrentProcess())) {
            given.parent = parent;
            given.parent_pid = one.th32ParentProcessID;
        } else if (parent) CloseHandle(parent);
        break;
    }
    if (all != INVALID_HANDLE_VALUE) CloseHandle(all);
}

static BOOL CALLBACK take_given(PINIT_ONCE once, PVOID unused, PVOID *more) {
    (void)once, (void)unused, (void)more;
    find_parent();
    WCHAR said[128];
    unsigned long long secret = 0, port = 0, stop = 0;
    DWORD n = GetEnvironmentVariableW(L"INTRA_WIN", said, 128), got = 0, held = 0;
    if (!n || n >= 128 || swscanf(said, L"%llu,%llu,%llu", &secret, &port, &stop) != 3) return TRUE;
    // Nothing this program starts hears of any of it.
    SetEnvironmentVariableW(L"INTRA_WIN", NULL);
    HANDLE from = (HANDLE)(uintptr_t)secret;
    while (held < sizeof given.secret && ReadFile(from, given.secret + held, (DWORD)sizeof given.secret - held, &got, NULL) && got) held += got;
    CloseHandle(from);
    given.port = (HANDLE)(uintptr_t)port;
    given.stop = (HANDLE)(uintptr_t)stop;
    SetHandleInformation(given.port, HANDLE_FLAG_INHERIT, 0);
    SetHandleInformation(given.stop, HANDLE_FLAG_INHERIT, 0);
    given.proves = held == sizeof given.secret;
    return TRUE;
}

static void take(void) { InitOnceExecuteOnce(&given_once, take_given, NULL, NULL); }

int getppid(void) {
    take();
    return given.parent ? (int)given.parent_pid : -1;
}

/// 1 while the process that started this one runs.
int intra_win_parent_runs(void) {
    take();
    return given.parent && WaitForSingleObject(given.parent, 0) == WAIT_TIMEOUT;
}

/// 1 when a hub gave this program a secret to prove.
int intra_win_is_started(void) {
    take();
    return given.proves && given.parent != NULL;
}

/// Tells the hub the port this program listens on, once.
int intra_win_report(int port) {
    take();
    uint16_t said = (uint16_t)port;
    DWORD wrote = 0;
    int ok = given.proves && given.port && WriteFile(given.port, &said, sizeof said, &wrote, NULL) && wrote == sizeof said;
    shut(&given.port);
    return ok;
}

/// 1 once the hub asked this program to stop.
int intra_win_asked(void) {
    take();
    return given.stop && WaitForSingleObject(given.stop, 0) == WAIT_OBJECT_0;
}

// ---- The other end of a connection ----

/// A moment, as `started_at` counts it.
uint64_t intra_win_now(void) {
    FILETIME now;
    GetSystemTimePreciseAsFileTime(&now);
    return (uint64_t)now.dwHighDateTime << 32 | now.dwLowDateTime;
}

/// The two ends of a connection on 127.0.0.1, in the network's byte order.
struct ends {
    DWORD my_addr, their_addr;
    u_short my_port, their_port;
};

static int ends_of(SOCKET socket, struct ends *out) {
    struct sockaddr_in mine = {0}, theirs = {0};
    int a = sizeof mine, b = sizeof theirs;
    if (getsockname(socket, (struct sockaddr *)&mine, &a) || getpeername(socket, (struct sockaddr *)&theirs, &b)) return 0;
    if (mine.sin_family != AF_INET || theirs.sin_family != AF_INET) return 0;
    *out = (struct ends){mine.sin_addr.s_addr, theirs.sin_addr.s_addr, mine.sin_port, theirs.sin_port};
    return out->their_addr == htonl(INADDR_LOOPBACK) && out->my_addr == htonl(INADDR_LOOPBACK);
}

/// The process that holds the other end of this very connection, by the kernel's table: both addresses and both ports,
/// and the connection still standing. 0 when there is none.
static DWORD holder_of(const struct ends *at) {
    DWORD size = 0, found = 0;
    MIB_TCPTABLE_OWNER_PID *table = NULL;
    for (int turn = 0; turn < 8; turn++) {
        DWORD code = GetExtendedTcpTable(table, &size, FALSE, AF_INET, TCP_TABLE_OWNER_PID_CONNECTIONS, 0);
        if (code == NO_ERROR && table) break;
        free(table);
        table = NULL;
        if (code != ERROR_INSUFFICIENT_BUFFER || !(table = malloc(size += 4096))) return 0;
    }
    if (!table) return 0;
    for (DWORD i = 0; i < table->dwNumEntries; i++) {
        const MIB_TCPROW_OWNER_PID *row = &table->table[i];
        // Their row: their end is its local one.
        if (row->dwState == MIB_TCP_STATE_ESTAB && row->dwLocalAddr == at->their_addr && (u_short)row->dwLocalPort == at->their_port
            && row->dwRemoteAddr == at->my_addr && (u_short)row->dwRemotePort == at->my_port) {
            found = row->dwOwningPid;
            break;
        }
    }
    free(table);
    return found;
}

/// The person's own, outside any sandbox: the same user as this process, no AppContainer, medium integrity or more.
static int is_the_persons(HANDLE process) {
    HANDLE theirs = NULL, mine = NULL;
    union {
        TOKEN_USER user;
        TOKEN_MANDATORY_LABEL label;
        unsigned char room[sizeof(TOKEN_MANDATORY_LABEL) + SECURITY_MAX_SID_SIZE];
    } one, two, level;
    DWORD n = 0, boxed = 1;
    int ok = OpenProcessToken(process, TOKEN_QUERY, &theirs) && OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &mine)
        && GetTokenInformation(theirs, TokenUser, &one, sizeof one, &n) && GetTokenInformation(mine, TokenUser, &two, sizeof two, &n)
        && EqualSid(one.user.User.Sid, two.user.User.Sid)
        && GetTokenInformation(theirs, TokenIsAppContainer, &boxed, sizeof boxed, &n) && !boxed
        && GetTokenInformation(theirs, TokenIntegrityLevel, &level, sizeof level, &n);
    if (ok) {
        PSID sid = level.label.Label.Sid;
        ok = *GetSidSubAuthority(sid, (DWORD)*GetSidSubAuthorityCount(sid) - 1) >= SECURITY_MANDATORY_MEDIUM_RID;
    }
    shut(&theirs);
    shut(&mine);
    return ok;
}

/// Why the other end of `socket` is not the process `want`: 0 when it is, 1 not a connection on this machine, 2 another
/// process's or nobody's, 3 it can't be opened, 4 it changed while it was looked at, 5 it was not there before the
/// connection, 6 another user, a sandbox or low integrity.
static int stranger(SOCKET socket, DWORD want, uint64_t since) {
    struct ends at;
    if (!ends_of(socket, &at)) return 1;
    if (!want || holder_of(&at) != want) return 2;
    // Held while the table is asked again: its id can be nobody else's meanwhile, so the second answer is of this one.
    HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | SYNCHRONIZE, FALSE, want);
    int why = !process ? 3 : holder_of(&at) != want || WaitForSingleObject(process, 0) != WAIT_TIMEOUT ? 4
        : started_at(process) >= since ? 5 : !is_the_persons(process) ? 6 : 0;
    shut(&process);
    return why;
}

/// `socket`'s other end is the child `pid`; or, with `pid` 0, the hub that started this program.
int intra_win_stranger(uint64_t socket, int pid, uint64_t since) {
    take();
    return stranger((SOCKET)socket, pid ? (DWORD)pid : given.parent ? given.parent_pid : 0, since);
}

// ---- The browser this hub belongs to ----

/// The process that listens on `port` of 127.0.0.1, by the kernel's table, and since when. 0 when there is none, or more than one.
static DWORD listener_on(u_short port, uint64_t *since) {
    DWORD size = 0, found = 0;
    MIB_TCPTABLE_OWNER_MODULE *table = NULL;
    for (int turn = 0; turn < 8; turn++) {
        DWORD code = GetExtendedTcpTable(table, &size, FALSE, AF_INET, TCP_TABLE_OWNER_MODULE_LISTENER, 0);
        if (code == NO_ERROR && table) break;
        free(table);
        table = NULL;
        if (code != ERROR_INSUFFICIENT_BUFFER || !(table = malloc(size += 4096))) return 0;
    }
    if (!table) return 0;
    for (DWORD i = 0; i < table->dwNumEntries; i++) {
        const MIB_TCPROW_OWNER_MODULE *row = &table->table[i];
        if ((u_short)row->dwLocalPort != port || (row->dwLocalAddr != htonl(INADDR_LOOPBACK) && row->dwLocalAddr != INADDR_ANY)) continue;
        if (row->dwLocalAddr == INADDR_ANY || (found && found != row->dwOwningPid)) {
            found = 0;
            break;
        }
        found = row->dwOwningPid;
        *since = (uint64_t)row->liCreateTimestamp.QuadPart;
    }
    free(table);
    return found;
}

/// 1 when both name one file: its volume and its number there.
static int is_one_file(const WCHAR *a, const WCHAR *b) {
    const WCHAR *paths[2] = {a, b};
    FILE_ID_INFO of[2];
    for (int i = 0; i < 2; i++) {
        HANDLE it = CreateFileW(paths[i], 0, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
        int ok = it != INVALID_HANDLE_VALUE && GetFileInformationByHandleEx(it, FileIdInfo, &of[i], sizeof of[i]);
        if (it != INVALID_HANDLE_VALUE) CloseHandle(it);
        if (!ok) return 0;
    }
    return memcmp(&of[0], &of[1], sizeof of[0]) == 0;
}

/// 1 when a process runs from the very place `want` names: a hard link of the file elsewhere would load the libraries beside it.
static int is_at(const WCHAR *runs, const WCHAR *want) {
    WCHAR at[4096];
    HANDLE it = CreateFileW(want, 0, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
    DWORD n = it == INVALID_HANDLE_VALUE ? 0 : GetFinalPathNameByHandleW(it, at, 4096, FILE_NAME_NORMALIZED | VOLUME_NAME_DOS);
    if (it != INVALID_HANDLE_VALUE) CloseHandle(it);
    if (!n || n >= 4096) return 0;
    WCHAR full[4096];
    n = GetLongPathNameW(runs, full, 4096);
    return n && n < 4096 && !_wcsicmp(wcsncmp(at, L"\\\\?\\", 4) ? at : at + 4, full);
}

/// 1 when a child of ours, or one of theirs, started it, however long ago and whether or not that child still runs.
static int is_in_our_jobs(HANDLE process) {
    BOOL is = FALSE;
    return ours_all && (!IsProcessInJob(process, ours_all, &is) || is);
}

/// 1 when a process this one started, or one of theirs, started `pid`. An id is followed to a parent only when that was
/// there first; one whose starter is gone ends the walk.
static int is_below_us(DWORD pid) {
    DWORD us = GetCurrentProcessId();
    HANDLE all = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
    if (all == INVALID_HANDLE_VALUE) return 1;
    int below = 1;
    for (int turn = 0; turn < 64; turn++) {
        PROCESSENTRY32W one = {.dwSize = sizeof one};
        DWORD parent = 0;
        for (BOOL more = Process32FirstW(all, &one); more; more = Process32NextW(all, &one))
            if (one.th32ProcessID == pid) parent = one.th32ParentProcessID;
        if (parent == us) break;
        HANDLE child = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
        HANDLE above = parent ? OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, parent) : NULL;
        int known = child && above && started_at(above) <= started_at(child);
        if (child) CloseHandle(child);
        if (above) CloseHandle(above);
        if (!known) {
            below = 0;
            break;
        }
        pid = parent;
    }
    CloseHandle(all);
    return below;
}

/// 1 when the process was started as one of Chromium's own children (`--type=`): its pages, extensions and network, which
/// what a tab runs can speak through. One whose words can't be read counts as one.
static int is_child_of_chromium(HANDLE process) {
    typedef LONG(NTAPI * Ask)(HANDLE, int, PVOID, ULONG, PULONG);
    HMODULE nt = GetModuleHandleW(L"ntdll.dll");
    Ask ask = nt ? (Ask)(void *)GetProcAddress(nt, "NtQueryInformationProcess") : NULL;
    ULONG size = 0;
    // ProcessCommandLineInformation: a UNICODE_STRING and its letters.
    struct words { USHORT bytes, room; WCHAR *text; } *said = NULL;
    if (!ask) return 1;
    ask(process, 60, NULL, 0, &size);
    int child = 1;
    if (size >= sizeof *said && (said = calloc(1, size + sizeof(WCHAR)))) {
        ULONG got = 0;
        if (ask(process, 60, said, size, &got) >= 0 && said->text && said->bytes) {
            said->text[said->bytes / sizeof(WCHAR)] = 0;
            child = wcsstr(said->text, L" --type=") != NULL;
        }
    }
    free(said);
    return child;
}

/// Who has the other end of the hub's connection from `port` to its `to`, or with `to` 0 who listens on `port`.
static DWORD has_port(int port, int to, uint64_t *since) {
    DWORD here = htonl(INADDR_LOOPBACK);
    struct ends at = {here, here, htons((u_short)to), htons((u_short)port)};
    return to ? holder_of(&at) : listener_on(at.their_port, since);
}

/// Why it is not the browser at `path` that listens on `port` of this machine, or with `to` that made the connection from
/// `port` to `to`, which the hub took at `since` (microseconds since 1970): 0 when it is, 1 nobody does, or not alone, 2 it
/// can't be opened, 3 it changed while it was looked at, 4 another user, a sandbox or low integrity, 5 another program, 6 one
/// of the browser's children, 7 this hub or what it started had it started, 8 it was not there before the connection.
int intra_win_not_browser(int port, int to, const char *path, uint64_t since) {
    // When the connection was taken, or the port: whoever has it was there before.
    uint64_t from = since * 10 + 116444736000000000ull, again = 0;
    DWORD pid = has_port(port, to, &from);
    if (!pid) return 1;
    // Held to the end: its id can be nobody else's meanwhile.
    HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | SYNCHRONIZE, FALSE, pid);
    if (!process) return 2;
    WCHAR *want = widen(path), runs[4096];
    DWORD n = 4096;
    int why = !is_the_persons(process) ? 4
        : !want || !QueryFullProcessImageNameW(process, 0, runs, &n) || !is_one_file(runs, want) || !is_at(runs, want) ? 5
        : is_child_of_chromium(process) ? 6 : is_in_our_jobs(process) || is_below_us(pid) ? 7
        : started_at(process) >= from ? 8
        : has_port(port, to, &again) != pid || WaitForSingleObject(process, 0) != WAIT_TIMEOUT ? 3 : 0;
    free(want);
    shut(&process);
    return why;
}

// ---- The secret of one start ----

/// HMAC-SHA256 by the system (CNG) over who proves ('H' the hub, 'P' the program), both ports and both sides' numbers.
/// `pid` 0: with this program's secret, else with the child's. 1 when `out` holds it.
static int mac_of(SOCKET socket, DWORD pid, unsigned char who, const unsigned char *hub, const unsigned char *program, unsigned char out[32]) {
    struct ends at;
    unsigned char key[32], said[1 + 2 + 2 + 32 + 32];
    int known = 0;
    if (!ends_of(socket, &at)) return 0;
    if (pid) {
        AcquireSRWLockShared(&children_lock);
        struct child *it = child_of(pid);
        if (it && it->proves) memcpy(key, it->secret, 32), known = 1;
        ReleaseSRWLockShared(&children_lock);
    } else if (intra_win_is_started()) memcpy(key, given.secret, 32), known = 1;
    if (!known) return 0;
    said[0] = who;
    // The program's port and the hub's, whichever end this is.
    memcpy(said + 1, pid ? &at.their_port : &at.my_port, 2);
    memcpy(said + 3, pid ? &at.my_port : &at.their_port, 2);
    memcpy(said + 5, hub, 32);
    memcpy(said + 37, program, 32);
    BCRYPT_ALG_HANDLE sha = NULL;
    BCRYPT_HASH_HANDLE hash = NULL;
    int ok = !BCryptOpenAlgorithmProvider(&sha, BCRYPT_SHA256_ALGORITHM, NULL, BCRYPT_ALG_HANDLE_HMAC_FLAG)
        && !BCryptCreateHash(sha, &hash, NULL, 0, key, sizeof key, 0) && !BCryptHashData(hash, said, sizeof said, 0)
        && !BCryptFinishHash(hash, out, 32, 0);
    if (hash) BCryptDestroyHash(hash);
    if (sha) BCryptCloseAlgorithmProvider(sha, 0);
    SecureZeroMemory(key, sizeof key);
    return ok;
}

int intra_win_mac(uint64_t socket, int pid, int who, const unsigned char *hub, const unsigned char *program, unsigned char *out) {
    return mac_of((SOCKET)socket, (DWORD)pid, (unsigned char)who, hub, program, out);
}

/// 1 when `mac` is that one, compared in a time that does not tell where it differs.
int intra_win_mac_holds(uint64_t socket, int pid, int who, const unsigned char *hub, const unsigned char *program, const unsigned char *mac) {
    unsigned char want[32];
    if (!mac_of((SOCKET)socket, (DWORD)pid, (unsigned char)who, hub, program, want)) return 0;
    volatile unsigned char differs = 0;
    for (int i = 0; i < 32; i++) differs |= want[i] ^ mac[i];
    SecureZeroMemory(want, sizeof want);
    return differs == 0;
}

/// 32 bytes of the system's own.
int intra_win_random(unsigned char *out) { return !BCryptGenRandom(NULL, out, 32, BCRYPT_USE_SYSTEM_PREFERRED_RNG); }

/// 1 when the two sockets are the two ends of one connection, so that no stranger took a place in a pair of ours.
int intra_win_paired(uint64_t one, uint64_t other) {
    struct ends a, b;
    return ends_of((SOCKET)one, &a) && ends_of((SOCKET)other, &b) && a.my_port == b.their_port && a.their_port == b.my_port;
}

/// Whether the hub hung up: 0 when the connection is over.
int intra_win_there(uint64_t socket) {
    fd_set some;
    FD_ZERO(&some);
    FD_SET((SOCKET)socket, &some);
    struct timeval none = {0, 0};
    char byte;
    return select(0, &some, NULL, NULL, &none) <= 0 || recv((SOCKET)socket, &byte, 1, MSG_PEEK) != 0;
}

// ---- What is not ported: nobody is told of ----

int getpgrp(void) { return -1; }
unsigned getuid(void) { return 0; }
int intra_watch(int pid) {
    (void)pid;
    return -1;
}
int intra_peer_pid(int io) {
    (void)io;
    return -1;
}

// ---- Folders and files ----

static int wide(const char *path, WCHAR *out, int room) {
    return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, out, room) > 0;
}

/// The Mac's rename that replaces nothing: `flags` is RENAME_EXCL (4), the only one asked for, and both folders are the
/// one the program is in.
int renameatx_np(int from_dir, const char *from, int to_dir, const char *to, unsigned flags) {
    (void)from_dir, (void)to_dir;
    WCHAR old[4096], new[4096];
    if (flags != 4 || !wide(from, old, 4096) || !wide(to, new, 4096)) {
        errno = EINVAL;
        return -1;
    }
    // Without MOVEFILE_REPLACE_EXISTING it fails when something is at `to`.
    if (MoveFileExW(old, new, 0)) return 0;
    DWORD why = GetLastError();
    errno = why == ERROR_ALREADY_EXISTS || why == ERROR_FILE_EXISTS ? EEXIST
            : why == ERROR_FILE_NOT_FOUND || why == ERROR_PATH_NOT_FOUND ? ENOENT
                                                                           : EACCES;
    return -1;
}

// ---- Processes: none is told of ----

int proc_listpids(uint32_t kind, uint32_t uid, void *out, int room) {
    (void)kind, (void)uid, (void)out, (void)room;
    return 0;
}

int proc_pidinfo(int pid, int what, uint64_t arg, void *out, int room) {
    (void)pid, (void)what, (void)arg, (void)out, (void)room;
    return 0;
}
