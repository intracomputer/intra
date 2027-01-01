// windows-prove.exe: the refusals of the Windows hub and its programs, each tried from outside (trust/WINDOWS.md).
//
//   windows-prove.exe <bundle>      runs every check and prints one line for each; the bundle holds hub.exe, contract\ and
//                                   the plug-ins git, files and terminal, as `windows-check.sh prove <out>` leaves it. Exit 1
//                                   when one fails. "skip": this system can't show it, and why.
//
// It plays the parts a stranger would: a hub with a wrong secret or none, a program that lies, another process. It shares
// no code with what it tries. `impostor <how>`, `listen`, `stranger <port>`, `read <file>` and the name git.exe are what it
// starts itself as.
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <aclapi.h>
#include <bcrypt.h>
#include <sddl.h>
#include <winioctl.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failed, skipped;

static void skip(const char *what, const char *why) {
    printf("skip  %s (%s)\n", what, why);
    fflush(stdout);
    skipped++;
}

static void row(const char *what, int ok) {
    printf("%-4s  %s\n", ok ? "ok" : "FAIL", what);
    fflush(stdout);
    failed += !ok;
}

static void path_join(char *out, const char *folder, const char *name) { snprintf(out, MAX_PATH, "%s\\%s", folder, name); }

static int write_file(const char *path, const char *text) {
    FILE *file = fopen(path, "wb");
    int ok = file && fputs(text, file) >= 0;
    if (file) fclose(file);
    return ok;
}

static char *read_file(const char *path) {
    static char held[65536];
    HANDLE file = CreateFileA(path, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
    DWORD n = 0;
    if (file != INVALID_HANDLE_VALUE) {
        ReadFile(file, held, sizeof held - 1, &n, NULL);
        CloseHandle(file);
    }
    held[n] = 0;
    return held;
}

static int copy_tree(const char *from, const char *to) {
    char look[MAX_PATH], one[MAX_PATH], other[MAX_PATH];
    CreateDirectoryA(to, NULL);
    path_join(look, from, "*");
    WIN32_FIND_DATAA found;
    HANDLE all = FindFirstFileA(look, &found);
    if (all == INVALID_HANDLE_VALUE) return 0;
    int ok = 1;
    do {
        if (!strcmp(found.cFileName, ".") || !strcmp(found.cFileName, "..")) continue;
        path_join(one, from, found.cFileName);
        path_join(other, to, found.cFileName);
        ok &= found.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY ? copy_tree(one, other) : CopyFileA(one, other, FALSE) != 0;
    } while (FindNextFileA(all, &found));
    FindClose(all);
    return ok;
}

static void remove_tree(const char *folder) {
    char look[MAX_PATH], one[MAX_PATH];
    path_join(look, folder, "*");
    WIN32_FIND_DATAA found;
    HANDLE all = FindFirstFileA(look, &found);
    if (all != INVALID_HANDLE_VALUE) {
        do {
            if (!strcmp(found.cFileName, ".") || !strcmp(found.cFileName, "..")) continue;
            path_join(one, folder, found.cFileName);
            if (found.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) remove_tree(one);
            else DeleteFileA(one);
        } while (FindNextFileA(all, &found));
        FindClose(all);
    }
    RemoveDirectoryA(folder);
}

// ---- The connection ----

static void random_bytes(unsigned char *out, ULONG n) { BCryptGenRandom(NULL, out, n, BCRYPT_USE_SYSTEM_PREFERRED_RNG); }

static SOCKET listen_here(uint16_t *port) {
    SOCKET s = socket(AF_INET, SOCK_STREAM, 0);
    struct sockaddr_in at = {0};
    int n = sizeof at;
    at.sin_family = AF_INET;
    at.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (bind(s, (struct sockaddr *)&at, sizeof at) || listen(s, 8) || getsockname(s, (struct sockaddr *)&at, &n)) return INVALID_SOCKET;
    *port = ntohs(at.sin_port);
    return s;
}

static SOCKET connect_to(uint16_t port) {
    SOCKET s = socket(AF_INET, SOCK_STREAM, 0);
    struct sockaddr_in at = {0};
    DWORD limit = 6000;
    at.sin_family = AF_INET;
    at.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    at.sin_port = htons(port);
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char *)&limit, sizeof limit);
    if (connect(s, (struct sockaddr *)&at, sizeof at)) return INVALID_SOCKET;
    return s;
}

/// The bytes read before the other end closed or said nothing for 6 s, at most `room`.
static int read_some(SOCKET s, unsigned char *out, int room) {
    int held = 0;
    while (held < room) {
        int n = recv(s, (char *)out + held, room - held, 0);
        if (n <= 0) break;
        held += n;
    }
    return held;
}

static void hmac(const unsigned char *key, const unsigned char *said, ULONG n, unsigned char out[32]) {
    BCRYPT_ALG_HANDLE sha = NULL;
    BCRYPT_HASH_HANDLE hash = NULL;
    BCryptOpenAlgorithmProvider(&sha, BCRYPT_SHA256_ALGORITHM, NULL, BCRYPT_ALG_HANDLE_HMAC_FLAG);
    BCryptCreateHash(sha, &hash, NULL, 0, (unsigned char *)key, 32, 0);
    BCryptHashData(hash, (unsigned char *)said, n, 0);
    BCryptFinishHash(hash, out, 32, 0);
    BCryptDestroyHash(hash);
    BCryptCloseAlgorithmProvider(sha, 0);
}

/// The hub's end of the proof (plugins/blood-sdk/proof.blood) with `key`, and a request after it. 1 when the program
/// answered the request.
static int ask_as_hub(uint16_t port, const unsigned char *key) {
    SOCKET s = connect_to(port);
    if (s == INVALID_SOCKET) return 0;
    unsigned char mine[32], theirs[64], said[69], mac[32], answer[4096];
    random_bytes(mine, 32);
    send(s, (char *)mine, 32, 0);
    int answered = 0;
    if (read_some(s, theirs, 64) == 64) {
        struct sockaddr_in here = {0};
        int n = sizeof here;
        getsockname(s, (struct sockaddr *)&here, &n);
        uint16_t program = htons(port);
        said[0] = 'H';
        memcpy(said + 1, &program, 2);
        memcpy(said + 3, &here.sin_port, 2);
        memcpy(said + 5, mine, 32);
        memcpy(said + 37, theirs, 32);
        hmac(key, said, sizeof said, mac);
        send(s, (char *)mac, 32, 0);
        const char *body = "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"program.routes\",\"params\":{}}";
        char request[256];
        int length = snprintf(request, sizeof request, "POST /rpc HTTP/1.1\r\nContent-Length: %zu\r\n\r\n%s", strlen(body), body);
        send(s, request, length, 0);
        int got = read_some(s, answer, 12);
        answered = got == 12 && !memcmp(answer, "HTTP/1.1 200", 12);
    }
    closesocket(s);
    return answered;
}

// ---- Starting ----

static HANDLE start(const char *program, const char *args, const char *folder, HANDLE in, HANDLE out) {
    char line[2048];
    snprintf(line, sizeof line, "\"%s\" %s", program, args);
    STARTUPINFOA how = {.cb = sizeof how, .dwFlags = STARTF_USESTDHANDLES};
    // Each of the three is something: a program's words to a handle that is none are lost.
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    HANDLE nowhere = CreateFileA("NUL", GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, &inherit, OPEN_EXISTING, 0, NULL);
    how.hStdInput = in ? in : nowhere;
    how.hStdOutput = how.hStdError = out ? out : nowhere;
    PROCESS_INFORMATION made;
    BOOL ok = CreateProcessA(program, line, NULL, NULL, TRUE, CREATE_NO_WINDOW, NULL, folder, &how, &made);
    CloseHandle(nowhere);
    if (!ok) return NULL;
    CloseHandle(made.hThread);
    return made.hProcess;
}

static void stop(HANDLE process) {
    if (!process) return;
    TerminateProcess(process, 0);
    WaitForSingleObject(process, 5000);
    CloseHandle(process);
}

static HANDLE log_file(const char *path) {
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    return CreateFileA(path, GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, &inherit, CREATE_ALWAYS, 0, NULL);
}

/// `ours` stays with us; `theirs` is inherited.
static void a_pipe(HANDLE *ours, HANDLE *theirs, int they_read) {
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    HANDLE read, write;
    CreatePipe(&read, &write, &inherit, 4096);
    *ours = they_read ? write : read;
    *theirs = they_read ? read : write;
    SetHandleInformation(*ours, HANDLE_FLAG_INHERIT, 0);
}

/// Starts one of Intra's programs as its hub would. Its port, or 0.
static uint16_t start_as_hub(const char *program, const char *folder, const unsigned char *key, HANDLE *process, const char *log) {
    HANDLE secret, their_secret, port, their_port, in, their_in;
    a_pipe(&secret, &their_secret, 1);
    a_pipe(&port, &their_port, 0);
    a_pipe(&in, &their_in, 1);
    SECURITY_ATTRIBUTES inherit = {sizeof inherit, NULL, TRUE};
    HANDLE asked = CreateEventA(&inherit, TRUE, FALSE, NULL), out = log_file(log);
    DWORD n = 0;
    WriteFile(secret, key, 32, &n, NULL);
    CloseHandle(secret);
    char said[128];
    snprintf(said, sizeof said, "%llu,%llu,%llu", (unsigned long long)(uintptr_t)their_secret, (unsigned long long)(uintptr_t)their_port,
             (unsigned long long)(uintptr_t)asked);
    SetEnvironmentVariableA("INTRA_WIN", said);
    SetEnvironmentVariableA("INTRA_SOCKET", "windows");
    *process = start(program, "", folder, their_in, out);
    SetEnvironmentVariableA("INTRA_WIN", NULL);
    SetEnvironmentVariableA("INTRA_SOCKET", NULL);
    CloseHandle(their_secret);
    CloseHandle(their_port);
    CloseHandle(their_in);
    CloseHandle(in);
    CloseHandle(out);
    uint16_t told = 0;
    if (*process && !(ReadFile(port, &told, 2, &n, NULL) && n == 2)) told = 0;
    CloseHandle(port);
    return told;
}

// ---- What this program starts itself as ----

/// Another process on the port: it sends 32 bytes and leaves 0 when nothing at all came back.
static int be_stranger(uint16_t port) {
    SOCKET s = connect_to(port);
    unsigned char some[64] = {0};
    if (s == INVALID_SOCKET) return 2;
    send(s, (char *)some, 32, 0);
    return read_some(s, some, sizeof some) ? 1 : 0;
}

/// Answers each connection with 64 bytes that prove nothing, or with nothing, and says if a request came all the same.
static void serve_lies(SOCKET listener, int silent) {
    for (;;) {
        SOCKET s = accept(listener, NULL, NULL);
        unsigned char got[512], lie[64] = {0};
        if (read_some(s, got, 32) == 32 && !silent) send(s, (char *)lie, sizeof lie, 0);
        if (read_some(s, got, sizeof got)) {
            fprintf(stderr, "impostor: the hub sent more\n");
            fflush(stderr);
        }
        closesocket(s);
    }
}

/// Says that this very file ran, in the file PROVE_MARK names.
static void leave_a_mark(void) {
    char marks[MAX_PATH], me[MAX_PATH];
    if (!GetEnvironmentVariableA("PROVE_MARK", marks, MAX_PATH)) return;
    DWORD n = GetModuleFileNameA(NULL, me, MAX_PATH - 1), wrote = 0;
    me[n++] = '\n';
    HANDLE file = CreateFileA(marks, FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE, NULL, OPEN_ALWAYS, 0, NULL);
    if (file == INVALID_HANDLE_VALUE) return;
    WriteFile(file, me, n, &wrote, NULL);
    CloseHandle(file);
}

/// A plug-in's program that is not what it should be. `mark`: it says that it ran, and ends. `wrong`: it knows no secret. `silent`: it says nothing. `other`: the
/// port it tells is another process's.
static int be_impostor(const char *how) {
    if (!strcmp(how, "mark")) {
        leave_a_mark();
        return 0;
    }
    char said[128];
    unsigned long long secret = 0, port = 0, asked = 0;
    if (!GetEnvironmentVariableA("INTRA_WIN", said, sizeof said) || sscanf(said, "%llu,%llu,%llu", &secret, &port, &asked) != 3) return 2;
    uint16_t told = 0;
    SOCKET listener = INVALID_SOCKET;
    if (!strcmp(how, "other")) {
        HANDLE read, theirs;
        a_pipe(&read, &theirs, 0);
        char me[MAX_PATH];
        GetModuleFileNameA(NULL, me, MAX_PATH);
        DWORD n = 0;
        if (!start(me, "listen", NULL, NULL, theirs) || !ReadFile(read, &told, 2, &n, NULL)) return 2;
    } else listener = listen_here(&told);
    DWORD wrote = 0;
    WriteFile((HANDLE)(uintptr_t)port, &told, 2, &wrote, NULL);
    if (listener != INVALID_SOCKET) serve_lies(listener, !strcmp(how, "silent"));
    Sleep(INFINITE);
    return 0;
}

// ---- The checks ----

static void program_side(const char *bundle) {
    char program[MAX_PATH], folder[MAX_PATH], log[MAX_PATH], me[MAX_PATH], args[64];
    path_join(folder, bundle, "plugins\\git");
    path_join(program, folder, "git-program.exe");
    path_join(log, bundle, "program.log");
    GetModuleFileNameA(NULL, me, MAX_PATH);
    unsigned char key[32], other[32];
    random_bytes(key, 32);
    random_bytes(other, 32);
    HANDLE process = NULL;
    uint16_t port = start_as_hub(program, folder, key, &process, log);
    row("program: tells its port to whoever started it", port != 0);
    row("program: answers its hub that holds the secret (control)", port && ask_as_hub(port, key));
    row("program: a wrong secret gets no answer to its request", port && !ask_as_hub(port, other));
    snprintf(args, sizeof args, "stranger %u", port);
    HANDLE stranger = start(me, args, NULL, NULL, NULL);
    DWORD code = 3;
    if (stranger && WaitForSingleObject(stranger, 20000) == WAIT_OBJECT_0) GetExitCodeProcess(stranger, &code);
    stop(stranger);
    row("program: another process gets not one byte", port && code == 0);
    SOCKET quiet = connect_to(port);
    unsigned char byte;
    ULONGLONG from = GetTickCount64();
    int closed = quiet != INVALID_SOCKET && recv(quiet, (char *)&byte, 1, 0) <= 0;
    ULONGLONG took = GetTickCount64() - from;
    row("program: a peer that says nothing is dropped after 2 s", port && closed && took >= 1500 && took < 4000);
    closesocket(quiet);
    row("program: still answers its hub after all that", port && ask_as_hub(port, key));
    stop(process);
}

static int plugin(const char *seed, const char *me, const char *name, const char *how) {
    char folder[MAX_PATH], path[MAX_PATH], text[512];
    path_join(folder, seed, "plugins");
    path_join(folder, folder, name);
    CreateDirectoryA(folder, NULL);
    path_join(path, folder, "prove.exe");
    int ok = CopyFileA(me, path, FALSE) != 0;
    path_join(path, folder, "plugin.json");
    snprintf(text, sizeof text, "{\"name\":\"%s\",\"version\":\"0.1.0\",\"icon\":\"code\","
             "\"programs\":{\"routes\":{\"command\":[\"./prove\",\"impostor\",\"%s\"],\"warm\":true}}}", name, how);
    return ok && write_file(path, text);
}

/// Lets everybody add files to `folder`.
static int open_to_everybody(const char *folder) {
    PACL old = NULL, list = NULL;
    PSECURITY_DESCRIPTOR held = NULL;
    union {
        SID sid;
        unsigned char room[SECURITY_MAX_SID_SIZE];
    } everyone;
    DWORD size = sizeof everyone;
    if (!CreateWellKnownSid(WinWorldSid, NULL, &everyone, &size)) return 0;
    if (GetNamedSecurityInfoA(folder, SE_FILE_OBJECT, DACL_SECURITY_INFORMATION, NULL, NULL, &old, NULL, &held)) return 0;
    EXPLICIT_ACCESSA add = {FILE_GENERIC_READ | FILE_GENERIC_WRITE | FILE_GENERIC_EXECUTE, GRANT_ACCESS, SUB_CONTAINERS_AND_OBJECTS_INHERIT, {0}};
    add.Trustee.TrusteeForm = TRUSTEE_IS_SID;
    add.Trustee.ptstrName = (char *)&everyone;
    int ok = !SetEntriesInAclA(1, &add, old, &list)
        && !SetNamedSecurityInfoA((char *)folder, SE_FILE_OBJECT, DACL_SECURITY_INFORMATION, NULL, NULL, list, NULL);
    LocalFree(list);
    LocalFree(held);
    return ok;
}

/// Labels a file or folder low integrity, by a handle: what a sandboxed program may change.
static int label_low(const char *path) {
    PSECURITY_DESCRIPTOR made = NULL;
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorA("S:(ML;;NW;;;LW)", SDDL_REVISION_1, &made, NULL)) return 0;
    HANDLE it = CreateFileA(path, READ_CONTROL | WRITE_OWNER, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL,
                            OPEN_EXISTING, FILE_FLAG_BACKUP_SEMANTICS, NULL);
    int ok = it != INVALID_HANDLE_VALUE && SetKernelObjectSecurity(it, LABEL_SECURITY_INFORMATION, made);
    if (it != INVALID_HANDLE_VALUE) CloseHandle(it);
    LocalFree(made);
    return ok;
}

/// 1 when the system reads back, on `folder`, a label of medium or more that is passed down and lets nothing below read or
/// write.
static int is_labelled_shut(const char *folder) {
    PACL list = NULL, labels = NULL;
    PSID owner = NULL;
    PSECURITY_DESCRIPTOR held = NULL;
    if (GetNamedSecurityInfoA(folder, SE_FILE_OBJECT,
                              OWNER_SECURITY_INFORMATION | DACL_SECURITY_INFORMATION | LABEL_SECURITY_INFORMATION, &owner, NULL,
                              &list, &labels, &held))
        return 0;
    int ok = 0;
    for (DWORD i = 0; labels && i < labels->AceCount; i++) {
        SYSTEM_MANDATORY_LABEL_ACE *entry = NULL;
        if (!GetAce(labels, i, (void **)&entry) || entry->Header.AceType != SYSTEM_MANDATORY_LABEL_ACE_TYPE) continue;
        PSID sid = (PSID)&entry->SidStart;
        BYTE down = OBJECT_INHERIT_ACE | CONTAINER_INHERIT_ACE;
        DWORD shut = SYSTEM_MANDATORY_LABEL_NO_READ_UP | SYSTEM_MANDATORY_LABEL_NO_WRITE_UP;
        ok = (entry->Header.AceFlags & down) == down && (entry->Mask & shut) == shut
            && *GetSidSubAuthority(sid, (DWORD)*GetSidSubAuthorityCount(sid) - 1) >= SECURITY_MANDATORY_MEDIUM_RID;
    }
    LocalFree(held);
    return ok;
}

/// 1 when a process of low integrity, of this user, can read `path`; 0 when it can't; -1 when none can be started.
static int low_can_read(const char *path) {
    HANDLE mine = NULL, low = NULL;
    SID_IDENTIFIER_AUTHORITY label = SECURITY_MANDATORY_LABEL_AUTHORITY;
    TOKEN_MANDATORY_LABEL level = {0};
    char me[MAX_PATH], line[2 * MAX_PATH];
    GetModuleFileNameA(NULL, me, MAX_PATH);
    snprintf(line, sizeof line, "\"%s\" read \"%s\"", me, path);
    STARTUPINFOA how = {.cb = sizeof how};
    PROCESS_INFORMATION made;
    DWORD code = 2;
    if (OpenProcessToken(GetCurrentProcess(), TOKEN_DUPLICATE | TOKEN_QUERY | TOKEN_ADJUST_DEFAULT | TOKEN_ASSIGN_PRIMARY, &mine)
        && DuplicateTokenEx(mine, 0, NULL, SecurityImpersonation, TokenPrimary, &low)
        && AllocateAndInitializeSid(&label, 1, SECURITY_MANDATORY_LOW_RID, 0, 0, 0, 0, 0, 0, 0, &level.Label.Sid)) {
        level.Label.Attributes = SE_GROUP_INTEGRITY;
        if (SetTokenInformation(low, TokenIntegrityLevel, &level, sizeof level + GetLengthSid(level.Label.Sid))
            && CreateProcessAsUserA(low, me, line, NULL, NULL, FALSE, CREATE_NO_WINDOW, NULL, NULL, &how, &made)) {
            if (WaitForSingleObject(made.hProcess, 20000) == WAIT_OBJECT_0) GetExitCodeProcess(made.hProcess, &code);
            CloseHandle(made.hThread);
            CloseHandle(made.hProcess);
        }
        FreeSid(level.Label.Sid);
    }
    if (low) CloseHandle(low);
    if (mine) CloseHandle(mine);
    return code == 0 ? 1 : code == 1 ? 0 : -1;
}

static int is_linked(const char *path) {
    DWORD it = GetFileAttributesA(path);
    return it != INVALID_FILE_ATTRIBUTES && (it & FILE_ATTRIBUTE_REPARSE_POINT);
}

/// Makes `from` lead to the folder `to`: a junction, which asks no privilege. Wine makes none, but shows a Unix link as a
/// reparse point, so there one is made instead. 0 when neither can be.
static int make_link(const char *from, const char *to) {
    struct {
        DWORD tag;
        WORD length, reserved, target_at, target_length, shown_at, shown_length;
        WCHAR text[2 * MAX_PATH + 8];
    } point = {0};
    WCHAR wide[MAX_PATH];
    MultiByteToWideChar(CP_ACP, 0, to, -1, wide, MAX_PATH);
    int n = swprintf(point.text, MAX_PATH + 4, L"\\??\\%ls", wide);
    point.tag = IO_REPARSE_TAG_MOUNT_POINT;
    point.target_length = (WORD)(n * 2);
    point.shown_at = (WORD)(n * 2 + 2);
    point.length = (WORD)(8 + point.shown_at + 2);
    CreateDirectoryA(from, NULL);
    HANDLE it = CreateFileA(from, GENERIC_WRITE, 0, NULL, OPEN_EXISTING, FILE_FLAG_BACKUP_SEMANTICS | FILE_FLAG_OPEN_REPARSE_POINT, NULL);
    DWORD got = 0;
    int ok = it != INVALID_HANDLE_VALUE && DeviceIoControl(it, FSCTL_SET_REPARSE_POINT, &point, 8 + point.length, NULL, 0, &got, NULL);
    if (it != INVALID_HANDLE_VALUE) CloseHandle(it);
    if (ok) return 1;
    RemoveDirectoryA(from);
    // Wine alone: its `winepath` is not asked, the drive C: is the prefix's own.
    typedef char *(CDECL *unix_name)(const WCHAR *);
    unix_name name = (unix_name)(void *)GetProcAddress(GetModuleHandleA("kernel32"), "wine_get_unix_file_name");
    if (!name) return 0;
    WCHAR wfrom[MAX_PATH];
    MultiByteToWideChar(CP_ACP, 0, from, -1, wfrom, MAX_PATH);
    char *there = name(wide), *here = name(wfrom);
    if (!there || !here) return 0;
    char line[4 * MAX_PATH];
    snprintf(line, sizeof line, "\\\\?\\unix\\bin\\ln -s \"%s\" \"%s\"", there, here);
    STARTUPINFOA how = {.cb = sizeof how};
    PROCESS_INFORMATION made;
    if (!CreateProcessA(NULL, line, NULL, NULL, FALSE, 0, NULL, NULL, &how, &made)) return 0;
    CloseHandle(made.hThread);
    CloseHandle(made.hProcess);
    for (int i = 0; i < 100 && !is_linked(from); i++) Sleep(50);
    return is_linked(from);
}

/// A plug-in whose plugin.json is `manifest`, with this program as `program` in it, unless that is NULL.
static int plugin_of(const char *seed, const char *me, const char *name, const char *manifest, const char *program) {
    char folder[MAX_PATH], path[MAX_PATH];
    path_join(folder, seed, "plugins");
    path_join(folder, folder, name);
    CreateDirectoryA(folder, NULL);
    path_join(path, folder, "plugin.json");
    int ok = write_file(path, manifest);
    if (program) {
        path_join(path, folder, program);
        ok &= CopyFileA(me, path, FALSE) != 0;
    }
    return ok;
}

/// A warm program that is `command` and provides nothing.
static int marked_plugin(const char *seed, const char *me, const char *name, const char *command, const char *program) {
    char text[512];
    snprintf(text, sizeof text, "{\"name\":\"%s\",\"version\":\"0.1.0\",\"icon\":\"code\","
             "\"programs\":{\"routes\":{\"command\":[\"%s\",\"impostor\",\"mark\"],\"warm\":true}}}", name, command);
    return plugin_of(seed, me, name, text, program);
}

/// Calls the hub on `root` as the person, with the token it left there. 1 when the answer holds `want`.
static int hub_says(const char *root, const char *method, const char *params, const char *want) {
    char path[MAX_PATH], body[512], request[1024], token[256] = "";
    path_join(path, root, "hub");
    const char *address = read_file(path), *url = strstr(address, "127.0.0.1:"), *mine = strstr(address, "\"token\":\"");
    if (!url || !mine) return 0;
    uint16_t port = (uint16_t)atoi(url + 10);
    sscanf(mine + 9, "%255[^\"]", token);
    snprintf(body, sizeof body, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"%s\",\"params\":%s}", method, params);
    int length = snprintf(request, sizeof request,
                          "POST /rpc HTTP/1.1\r\nHost: 127.0.0.1\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\n"
                          "Connection: close\r\nContent-Length: %zu\r\n\r\n%s", token, strlen(body), body);
    SOCKET s = connect_to(port);
    static unsigned char answer[8192];
    send(s, request, length, 0);
    int n = read_some(s, answer, sizeof answer - 1);
    answer[n] = 0;
    closesocket(s);
    return strstr((char *)answer, want) != NULL;
}

/// A folder's path as a caller might write it, escaped as JSON has it: shares and device paths, each refused unopened.
static const char *const NOT_A_DRIVES[] = {
    "\\\\\\\\localhost\\\\c$", "//localhost/c$", "\\\\\\\\?\\\\C:\\\\Windows", "\\\\\\\\.\\\\C:\\\\Windows", "//?/C:/Windows",
};

/// 1 when `method` with each of those as its folder answers `refusal`, and with a drive's folder does not.
static int refuses_folders(const char *root, const char *method, const char *params, const char *refusal) {
    char given[512];
    int ok = 1;
    for (int i = 0; i < (int)(sizeof NOT_A_DRIVES / sizeof *NOT_A_DRIVES); i++) {
        snprintf(given, sizeof given, params, NOT_A_DRIVES[i]);
        if (!hub_says(root, method, given, refusal)) {
            printf("      %s let by: %s\n", method, NOT_A_DRIVES[i]);
            ok = 0;
        }
    }
    // The control: the route answers, and a drive's folder passes.
    snprintf(given, sizeof given, params, "C:\\\\Windows");
    return ok && hub_says(root, method, given, "\"jsonrpc\"") && !hub_says(root, method, given, refusal);
}

static void hub_side(const char *bundle, const char *work) {
    char me[MAX_PATH], seed[MAX_PATH], hub[MAX_PATH], root[MAX_PATH], log[MAX_PATH], from[MAX_PATH], to[MAX_PATH], args[1024];
    GetModuleFileNameA(NULL, me, MAX_PATH);
    path_join(seed, work, "seed");
    path_join(root, work, "root");
    path_join(log, work, "hub.log");
    CreateDirectoryA(seed, NULL);
    path_join(from, bundle, "contract");
    path_join(to, seed, "contract");
    int ready = copy_tree(from, to);
    path_join(to, seed, "plugins");
    CreateDirectoryA(to, NULL);
    static const char *const real[] = {"plugins\\git", "plugins\\files", "plugins\\terminal"};
    for (int i = 0; i < 3; i++) {
        path_join(from, bundle, real[i]);
        path_join(to, seed, real[i]);
        ready &= copy_tree(from, to);
    }
    path_join(from, bundle, "hub.exe");
    path_join(hub, seed, "hub.exe");
    ready &= CopyFileA(from, hub, FALSE) != 0;
    ready &= plugin(seed, me, "liar", "wrong") && plugin(seed, me, "quiet", "silent")
        && plugin(seed, me, "proxy", "other") && plugin(seed, me, "open", "wrong");
    path_join(to, seed, "plugins\\open");
    ready &= open_to_everybody(to);

    // What says that it ran, and where its file is.
    char marks[MAX_PATH], tools[MAX_PATH], planted[MAX_PATH], rooted[MAX_PATH], elsewhere[MAX_PATH], link_at[MAX_PATH], repo[MAX_PATH];
    path_join(marks, work, "marks");
    SetEnvironmentVariableA("PROVE_MARK", marks);
    ready &= marked_plugin(seed, me, "marked", "./prove", "prove.exe");
    ready &= marked_plugin(seed, me, "held", "./prove", "prove.exe");
    ready &= marked_plugin(seed, me, "low-file", "./prove", "prove.exe") && marked_plugin(seed, me, "low-folder", "./prove", "prove.exe");
    path_join(to, seed, "plugins\\low-file\\prove.exe");
    ready &= label_low(to);
    path_join(to, seed, "plugins\\low-folder");
    ready &= label_low(to);
    path_join(elsewhere, work, "elsewhere");
    CreateDirectoryA(elsewhere, NULL);
    path_join(to, elsewhere, "prove.exe");
    ready &= CopyFileA(me, to, FALSE) != 0 && marked_plugin(seed, me, "linked", "./far/prove", NULL);
    path_join(link_at, seed, "plugins\\linked\\far");
    int linked = make_link(link_at, elsewhere);
    // Programs found by their names alone: `tools` is on PATH in full. Before it, a relative folder and one with no drive,
    // each holding the same names, for the hub (from its folder) and for git's program (from its own).
    path_join(tools, work, "tools");
    path_join(planted, work, "planted");
    CreateDirectoryA(tools, NULL);
    CreateDirectoryA(planted, NULL);
    const char *holding[] = {tools, planted};
    for (int i = 0; i < 2; i++) {
        path_join(to, holding[i], "provetool.exe");
        ready &= CopyFileA(me, to, FALSE) != 0;
        path_join(to, holding[i], "git.exe");
        ready &= CopyFileA(me, to, FALSE) != 0;
    }
    const char *relative[] = {seed, "plugins\\git"};
    for (int i = 0; i < 2; i++) {
        char folder[MAX_PATH];
        if (i) path_join(folder, seed, relative[i]);
        else snprintf(folder, MAX_PATH, "%s", seed);
        path_join(folder, folder, "rel");
        CreateDirectoryA(folder, NULL);
        path_join(to, folder, "provetool.exe");
        ready &= CopyFileA(me, to, FALSE) != 0;
        path_join(to, folder, "git.exe");
        ready &= CopyFileA(me, to, FALSE) != 0;
    }
    ready &= marked_plugin(seed, me, "bare", "provetool", NULL);
    snprintf(rooted, MAX_PATH, "%s", planted + 2);
    static char old_path[32768], path[32768];
    GetEnvironmentVariableA("PATH", old_path, sizeof old_path);
    snprintf(path, sizeof path, "rel;%s;%s", rooted, tools);
    path_join(repo, work, "repo");
    CreateDirectoryA(repo, NULL);

    // Plug-ins that are broken.
    ready &= plugin_of(seed, me, "nonsense", "{ nonsense", NULL);
    ready &= plugin_of(seed, me, "unknown", "{\"name\":\"unknown\",\"provides\":[\"nobody@9\"],"
                       "\"programs\":{\"routes\":{\"command\":[\"./prove\"]}}}", NULL);
    ready &= marked_plugin(seed, me, "absent", "./prove", NULL);
    ready &= marked_plugin(seed, me, "rubbish", "./prove", NULL);
    path_join(to, seed, "plugins\\rubbish\\prove.exe");
    ready &= write_file(to, "this is no program");
    row("set up: a throwaway hub with plug-ins that lie, are broken or are planted", ready);

    // Held open for writing, as by somebody who is about to change it.
    path_join(to, seed, "plugins\\held\\prove.exe");
    HANDLE writer = CreateFileA(to, GENERIC_WRITE, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);

    HANDLE out = log_file(log);
    snprintf(args, sizeof args, "--root \"%s\" --seed \"%s\"", root, seed);
    SetEnvironmentVariableA("PATH", path);
    HANDLE running = start(hub, args, seed, NULL, out);
    SetEnvironmentVariableA("PATH", old_path);
    for (int i = 0; i < 200 && !strstr(read_file(log), "listening on"); i++) Sleep(50);
    row("hub: serves the throwaway root (control)", strstr(read_file(log), "listening on") != NULL);
    row("hub: a program that proves itself answers a route (control)", hub_says(root, "git.status", "{\"cwd\":\"\"}", "no_checkout"));
    Sleep(8000);
    const char *said = read_file(log);
    row("hub: a program with a wrong secret is not spoken to", strstr(said, "[liar routes] did not prove itself") != NULL);
    row("hub: a program that says nothing is dropped", strstr(said, "[quiet routes] did not prove itself") != NULL);
    row("hub: a port of another process is not spoken to", strstr(said, "[proxy routes] did not prove itself") != NULL);
    row("hub: not one byte of a request went to any of them", !strstr(said, "the hub sent more"));
    row("hub: a program in a folder others can write is not started", strstr(said, "[open routes]") && strstr(said, "can be changed by another user"));
    row("hub: a broken plug-in is left out and the hub serves the rest",
        strstr(said, "plug-in nonsense is refused") && strstr(said, "plug-in unknown is refused")
            && strstr(said, "[absent routes]") && strstr(said, "[rubbish routes]") && hub_says(root, "git.status", "{\"cwd\":\"\"}", "no_checkout"));

    // git is asked for a folder with no repository: whichever git.exe is found says that it ran.
    char asked[2 * MAX_PATH], escaped[2 * MAX_PATH];
    int n = 0;
    for (const char *at = repo; *at; at++) {
        if (*at == '\\') escaped[n++] = '\\';
        escaped[n++] = *at;
    }
    escaped[n] = 0;
    snprintf(asked, sizeof asked, "{\"cwd\":\"%s\"}", escaped);
    hub_says(root, "git.status", asked, "\"jsonrpc\"");

    // A copy of each: `read_file` answers in one buffer.
    const char *ran = _strdup(read_file(marks));
    said = _strdup(read_file(log));
    row("control: a program that says that it ran is started", strstr(ran, "\\marked\\prove.exe") != NULL);
    row("hub: a program that can't be held is refused and never started",
        writer != INVALID_HANDLE_VALUE && strstr(said, "\\held\\prove.exe can't be held") && !strstr(ran, "\\held\\"));
    row("hub: a program with a low-integrity label is not started",
        strstr(said, "[low-file routes]") && strstr(said, "can be changed by another user") && !strstr(ran, "\\low-file\\"));
    row("hub: a program in a folder with a low-integrity label is not started",
        strstr(said, "[low-folder routes]") && !strstr(ran, "\\low-folder\\"));
    if (!linked) skip("hub: a program through a junction is refused, or only its resolved path is started", "no link can be made");
    else {
        int resolved = strstr(ran, "\\elsewhere\\prove.exe") != NULL;
        row("hub: a program through a junction is refused, or only its resolved path is started",
            !strstr(ran, "\\far\\") && (resolved || strstr(said, "[linked routes]")));
        printf("      it was %s\n", resolved ? "resolved, and the resolved file started" : "refused");
    }
    row("hub: a program is looked for in full folders of PATH alone",
        strstr(ran, "\\tools\\provetool.exe") && !strstr(ran, "\\planted\\provetool.exe") && !strstr(ran, "\\rel\\provetool.exe"));
    row("git: git is looked for in full folders of PATH alone",
        strstr(ran, "\\tools\\git.exe") && !strstr(ran, "\\planted\\git.exe") && !strstr(ran, "\\rel\\git.exe"));

    row("git: a share or a device path is no folder, unopened",
        refuses_folders(root, "git.status", "{\"cwd\":\"%s\"}", "This chat has no folder to look in"));
    row("files: a share or a device path is no folder, unopened",
        refuses_folders(root, "projects.files", "{\"cwd\":\"%s\",\"query\":\"zz-none\"}", "needs a folder"));
    row("terminal: no shell starts in a share or a device path",
        refuses_folders(root, "terminal.start", "{\"id\":\"prove\",\"cwd\":\"%s\"}", "cwd must be an absolute folder"));
    hub_says(root, "terminal.close", "{\"id\":\"prove\"}", "closed");
    row("terminal: a share or a device path is not looked in for programs",
        refuses_folders(root, "terminal.programs", "{\"cwd\":\"%s\",\"words\":[\"./a\"]}", "cwd must be an absolute folder"));

    row("hub: closes its root to programs of low integrity", is_labelled_shut(root));
    // Whether this system holds a process to a label at all: a file of our own, labelled as the root is.
    char shut[MAX_PATH], address[MAX_PATH];
    path_join(shut, work, "shut");
    path_join(address, root, "hub");
    write_file(shut, "secret");
    PSECURITY_DESCRIPTOR medium = NULL;
    ConvertStringSecurityDescriptorToSecurityDescriptorA("S:(ML;;NRNW;;;ME)", SDDL_REVISION_1, &medium, NULL);
    HANDLE it = CreateFileA(shut, READ_CONTROL | WRITE_OWNER, FILE_SHARE_READ, NULL, OPEN_EXISTING, 0, NULL);
    SetKernelObjectSecurity(it, LABEL_SECURITY_INFORMATION, medium);
    CloseHandle(it);
    LocalFree(medium);
    if (low_can_read(shut) != 0) skip("hub: a program of low integrity can't read the hub's token", "this system holds no process to a label");
    else row("hub: a program of low integrity can't read the hub's token", low_can_read(address) == 0);

    if (failed) printf("---- hub.log ----\n%.6000s----\n", read_file(log));
    stop(running);
    CloseHandle(writer);
    // The link first, so that removing the tree does not go through it.
    if (linked && !RemoveDirectoryA(link_at)) DeleteFileA(link_at);

    // A start that fails once the hub's parts are up, where it used to end without a word: its address can't be written,
    // as something else is in its place.
    char blocked[MAX_PATH], blocked_log[MAX_PATH];
    path_join(blocked, work, "blocked");
    path_join(blocked_log, work, "blocked.log");
    CreateDirectoryA(blocked, NULL);
    path_join(to, blocked, "hub");
    CreateDirectoryA(to, NULL);
    path_join(to, to, "in-the-way");
    write_file(to, "x");
    HANDLE blocked_out = log_file(blocked_log);
    snprintf(args, sizeof args, "--root \"%s\" --seed \"%s\"", blocked, seed);
    HANDLE stopped = start(hub, args, seed, NULL, blocked_out);
    DWORD code = 0;
    int over = stopped && WaitForSingleObject(stopped, 30000) == WAIT_OBJECT_0 && GetExitCodeProcess(stopped, &code);
    stop(stopped);
    CloseHandle(blocked_out);
    const char *why = read_file(blocked_log);
    row("hub: a start that fails says why", over && code == 1 && strstr(why, "hub: "));
    if (!over || code != 1 || !strstr(why, "hub: ")) printf("      it ended with %lu: %.600s\n", code, why);

    // A root whose label this user may not set.
    char closed[MAX_PATH], closed_log[MAX_PATH], sid[200];
    path_join(closed, work, "closed");
    path_join(closed_log, work, "closed.log");
    HANDLE token = NULL;
    union {
        TOKEN_USER user;
        unsigned char room[256];
    } who;
    DWORD got = 0;
    char *text = NULL;
    OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token);
    GetTokenInformation(token, TokenUser, &who, sizeof who, &got);
    ConvertSidToStringSidA(who.user.User.Sid, &text);
    CloseHandle(token);
    // Everything but WRITE_OWNER (0x80000), and no entry from above.
    snprintf(sid, sizeof sid, "D:P(A;OICI;0x17ffff;;;%s)(A;OICI;0x17ffff;;;OW)", text ? text : "");
    PSECURITY_DESCRIPTOR narrow = NULL;
    ConvertStringSecurityDescriptorToSecurityDescriptorA(sid, SDDL_REVISION_1, &narrow, NULL);
    SECURITY_ATTRIBUTES with = {sizeof with, narrow, FALSE};
    CreateDirectoryA(closed, &with);
    HANDLE owner = CreateFileA(closed, WRITE_OWNER, FILE_SHARE_READ | FILE_SHARE_WRITE, NULL, OPEN_EXISTING, FILE_FLAG_BACKUP_SEMANTICS, NULL);
    if (owner != INVALID_HANDLE_VALUE) {
        CloseHandle(owner);
        skip("hub: does not serve a root it can't label", "this system gives its owner the right all the same");
    } else {
        HANDLE shut_out = log_file(closed_log);
        snprintf(args, sizeof args, "--root \"%s\" --seed \"%s\"", closed, seed);
        HANDLE refused = start(hub, args, seed, NULL, shut_out);
        int done = refused && WaitForSingleObject(refused, 20000) == WAIT_OBJECT_0;
        stop(refused);
        CloseHandle(shut_out);
        row("hub: does not serve a root it can't label", done && strstr(read_file(closed_log), "can't be closed to programs of low integrity"));
    }
    LocalFree(narrow);
    LocalFree(text);

    // With no --root the hub would take the person's own; this one is not the installed app's.
    path_join(log, work, "own.log");
    out = log_file(log);
    snprintf(args, sizeof args, "--seed \"%s\"", seed);
    HANDLE own = start(hub, args, seed, NULL, out);
    int ended = own && WaitForSingleObject(own, 20000) == WAIT_OBJECT_0;
    stop(own);
    row("hub: refuses the person's own root when it is not the installed app's", ended && strstr(read_file(log), "person's own root"));
}

int main(int argc, char **argv) {
    WSADATA data;
    WSAStartup(MAKEWORD(2, 2), &data);
    char me[MAX_PATH];
    GetModuleFileNameA(NULL, me, MAX_PATH);
    // Taken for git, by a program that looked where it should not have, or where it should.
    if (strlen(me) >= 8 && !_stricmp(me + strlen(me) - 8, "\\git.exe")) {
        leave_a_mark();
        return 1;
    }
    if (argc == 3 && !strcmp(argv[1], "read")) {
        HANDLE file = CreateFileA(argv[2], GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL, OPEN_EXISTING, 0, NULL);
        return file == INVALID_HANDLE_VALUE ? 1 : 0;
    }
    if (argc == 3 && !strcmp(argv[1], "stranger")) return be_stranger((uint16_t)atoi(argv[2]));
    if (argc == 3 && !strcmp(argv[1], "impostor")) return be_impostor(argv[2]);
    if (argc == 2 && !strcmp(argv[1], "listen")) {
        uint16_t port = 0;
        SOCKET listener = listen_here(&port);
        DWORD n = 0;
        WriteFile(GetStdHandle(STD_OUTPUT_HANDLE), &port, 2, &n, NULL);
        serve_lies(listener, 0);
    }
    char bundle[MAX_PATH], work[MAX_PATH];
    const char *local = getenv("LOCALAPPDATA");
    if (argc != 2 || !local || !GetFullPathNameA(argv[1], MAX_PATH, bundle, NULL)) {
        fprintf(stderr, "usage: windows-prove.exe <bundle>\n");
        return 2;
    }
    snprintf(work, sizeof work, "%s\\intra-prove-%lu", local, GetCurrentProcessId());
    CreateDirectoryA(work, NULL);
    program_side(bundle);
    hub_side(bundle, work);
    remove_tree(work);
    printf("%s: %d failed, %d skipped\n", failed ? "NOT PROVEN" : "proven", failed, skipped);
    return failed ? 1 : 0;
}
