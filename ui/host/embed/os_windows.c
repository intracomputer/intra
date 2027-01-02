// What host.c asks of Windows (os.h).
#define COBJMACROS
#include "os.h"
#include <windows.h>
#include <io.h>
#include <shellapi.h>
#include <shlobj.h>
#include <stdio.h>
#include <stdlib.h>
#include <wchar.h>

double os_now(void) {
    LARGE_INTEGER at, a_second;
    QueryPerformanceCounter(&at);
    QueryPerformanceFrequency(&a_second);
    return (double)at.QuadPart / (double)a_second.QuadPart;
}

static bool narrow(const WCHAR *from, char *out, size_t cap) {
    if (WideCharToMultiByte(CP_UTF8, WC_ERR_INVALID_CHARS, from, -1, out, (int)cap, NULL, NULL) > 0) return true;
    out[0] = 0;
    return false;
}

static bool widen(const char *from, WCHAR *out, int cap) { return MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, from, -1, out, cap) > 0; }

// A path as the rest of Intra writes it: UTF-8, with "/".
static bool said(const WCHAR *from, char *out, size_t cap) {
    if (!narrow(from, out, cap)) return false;
    for (char *p = out; *p; p++)
        if (*p == '\\') *p = '/';
    return true;
}

void os_beside(char *out, size_t cap, const char *name) {
    static const char here;
    HMODULE us = NULL;
    WCHAR path[PATH_BYTES];
    char mine[PATH_BYTES];
    out[0] = 0;
    if (!GetModuleHandleExW(GET_MODULE_HANDLE_EX_FLAG_FROM_ADDRESS | GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, (LPCWSTR)&here, &us)) return;
    DWORD n = GetModuleFileNameW(us, path, PATH_BYTES);
    WCHAR *slash = n && n < PATH_BYTES ? wcsrchr(path, L'\\') : NULL;
    if (!slash) return;
    *slash = 0;
    if (narrow(path, mine, sizeof mine)) snprintf(out, cap, "%s\\%s", mine, name);
}

void os_root(char *out, size_t cap) {
    out[0] = 0;
    int n = 0;
    LPWSTR *args = CommandLineToArgvW(GetCommandLineW(), &n);
    if (!args) return;
    static const WCHAR flag[] = L"--intra-root=";
    const size_t len = sizeof flag / sizeof *flag - 1;
    for (int i = 1; i < n; i++)
        if (!wcsncmp(args[i], flag, len) && args[i][len]) narrow(args[i] + len, out, cap);
    LocalFree(args);
}

bool os_fresh(const char *root) {
    WCHAR path[PATH_BYTES + 2];
    if (!root[0]) return false;
    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, root, -1, path, PATH_BYTES);
    if (n <= 1) return false;
    if (GetFileAttributesW(path) == INVALID_FILE_ATTRIBUTES) {
        // FILE, not PATH: the folder it would be in is there.
        return GetLastError() == ERROR_FILE_NOT_FOUND;
    }
    wcscpy(path + n - 1, L"\\*");
    WIN32_FIND_DATAW e;
    HANDLE d = FindFirstFileW(path, &e);
    if (d == INVALID_HANDLE_VALUE) return false;
    bool only = true;
    do {
        char name[MAX_PATH * 3];
        only = narrow(e.cFileName, name, sizeof name) && (!strcmp(name, ".") || !strcmp(name, "..") || os_ours(name));
    } while (only && FindNextFileW(d, &e));
    if (only && GetLastError() != ERROR_NO_MORE_FILES) only = false;
    FindClose(d);
    return only;
}

// An errand with a thread is a file on its way to the Recycle Bin. ShellExecute answers at once: its errand has none.
struct Errand {
    HANDLE thread;
    bool failed;
    WCHAR path[PATH_BYTES];
    char at[PATH_BYTES];  // where the bin keeps it, "" where that can't be told
};
static Errand done;

// A try on a desktop no screen shows opens nothing: what it asked would show on the person's own.
static bool unseen(void) {
    wchar_t desktop[64] = { 0 };
    DWORD n = 0;
    return GetUserObjectInformationW(GetThreadDesktop(GetCurrentThreadId()), UOI_NAME, desktop, sizeof desktop - 2, &n) && _wcsicmp(desktop, L"Default");
}

static Errand *shell(const wchar_t *verb, const wchar_t *what) {
    if (unseen()) return &done;
    return (INT_PTR)ShellExecuteW(NULL, verb, what, NULL, NULL, SW_SHOWNORMAL) > 32 ? &done : NULL;
}

Errand *os_open(const char *url) {
    wchar_t wide[8192];
    return widen(url, wide, 8192) ? shell(L"open", wide) : NULL;
}

static BOOL CALLBACK ours(HWND window, LPARAM out) {
    DWORD program = 0;
    WCHAR kind[32] = { 0 };
    GetWindowThreadProcessId(window, &program);
    GetClassNameW(window, kind, 32);
    if (program != GetCurrentProcessId() || !IsWindowVisible(window) || GetWindow(window, GW_OWNER) || wcscmp(kind, L"Chrome_WidgetWin_1")) return TRUE;
    *(HWND *)out = window;
    return FALSE;
}

// Windows may only let our button on the taskbar blink.
void os_front(const char *parent) {
    (void)parent;
    HWND window = NULL;
    if (unseen()) return;
    EnumWindows(ours, (LPARAM)&window);
    if (!window) return;
    if (IsIconic(window)) ShowWindow(window, SW_RESTORE);
    SetForegroundWindow(window);
}

Errand *os_show(const char *folder) {
    WCHAR wide[PATH_BYTES];
    if (!os_absolute(folder) || !widen(folder, wide, PATH_BYTES)) return NULL;
    for (WCHAR *p = wide; *p; p++)
        if (*p == L'/') *p = L'\\';
    DWORD is = GetFileAttributesW(wide);
    return is != INVALID_FILE_ATTRIBUTES && (is & FILE_ATTRIBUTE_DIRECTORY) ? shell(L"explore", wide) : NULL;
}

int os_ran(Errand *errand, char *at, size_t cap) {
    if (cap) at[0] = 0;
    if (!errand->thread) return 1;
    if (WaitForSingleObject(errand->thread, 0) == WAIT_TIMEOUT) return 0;
    bool failed = errand->failed;
    if (!failed) snprintf(at, cap, "%s", errand->at);
    os_unrun(errand);
    return failed ? 2 : 1;
}

// A move that has begun is waited for: it is short, and a file is not left half way.
void os_unrun(Errand *errand) {
    if (!errand || !errand->thread) return;
    WaitForSingleObject(errand->thread, INFINITE);
    CloseHandle(errand->thread);
    free(errand);
}

// ---- The dialogs. Windows' own stops its thread until the person is done, so each gets a thread of its own.

struct Choice {
    volatile LONG holders;  // the window and the thread: the last one to let go frees it
    volatile LONG how;      // 0 open, then as os_chosen answers
    volatile LONG unwanted;
    unsigned what;
    HWND owner;
    DWORD thread;
    char *got;              // paths, each ended by a NUL, then one more
    size_t n;
};

static void let_go(Choice *c) {
    if (InterlockedDecrement(&c->holders)) return;
    free(c->got);
    free(c);
}

static bool add(Choice *c, const char *path) {
    size_t len = strlen(path);
    char *more = realloc(c->got, c->n + len + 2);
    if (!more) return false;
    c->got = more;
    memcpy(c->got + c->n, path, len + 1);
    c->n += len + 1;
    c->got[c->n] = 0;
    return true;
}

// What was chosen into `c`: false when the dialog could not be shown or read.
static bool ask(Choice *c) {
    IFileOpenDialog *dialog = NULL;
    if (FAILED(CoCreateInstance(&CLSID_FileOpenDialog, NULL, CLSCTX_INPROC_SERVER, &IID_IFileOpenDialog, (void **)&dialog))) return false;
    DWORD options = 0;
    bool ok = SUCCEEDED(IFileOpenDialog_GetOptions(dialog, &options));
    options |= FOS_FORCEFILESYSTEM | FOS_FILEMUSTEXIST;
    if (c->what == CHOOSE_FILES) options |= FOS_ALLOWMULTISELECT;
    ok = ok && SUCCEEDED(IFileOpenDialog_SetOptions(dialog, options));
    IFileOpenDialog_SetTitle(dialog, c->what == CHOOSE_FILES ? L"Attach files" : L"Open File");
    HRESULT shown = ok && !c->unwanted ? IFileOpenDialog_Show(dialog, c->owner) : E_FAIL;
    // The person's Cancel: nothing was chosen.
    bool cancelled = shown == HRESULT_FROM_WIN32(ERROR_CANCELLED);
    ok = cancelled || SUCCEEDED(shown);
    IShellItemArray *all = NULL;
    DWORD count = 0;
    if (ok && !cancelled) ok = SUCCEEDED(IFileOpenDialog_GetResults(dialog, &all)) && SUCCEEDED(IShellItemArray_GetCount(all, &count));
    for (DWORD i = 0; ok && i < count; i++) {
        IShellItem *item = NULL;
        WCHAR *wide = NULL;
        char path[PATH_BYTES];
        if (SUCCEEDED(IShellItemArray_GetItemAt(all, i, &item)) && SUCCEEDED(IShellItem_GetDisplayName(item, SIGDN_FILESYSPATH, &wide)) &&
            said(wide, path, sizeof path))
            ok = add(c, path);
        CoTaskMemFree(wide);
        if (item) IShellItem_Release(item);
    }
    if (all) IShellItemArray_Release(all);
    IFileOpenDialog_Release(dialog);
    return ok && (c->got || add(c, ""));
}

static DWORD WINAPI choosing(void *given) {
    Choice *c = given;
    bool ok = false;
    if (SUCCEEDED(CoInitializeEx(NULL, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE))) {
        ok = ask(c);
        CoUninitialize();
    }
    InterlockedExchange(&c->how, ok ? 1 : 2);
    let_go(c);
    return 0;
}

Choice *os_choose(unsigned what, const char *parent) {
    (void)parent;
    Choice *c = calloc(1, sizeof *c);
    if (!c) return NULL;
    c->holders = 2;
    c->what = what;
    c->owner = GetActiveWindow();  // of this thread, which is the browser's: the window the person is in
    HANDLE thread = CreateThread(NULL, 0, choosing, c, 0, &c->thread);
    if (!thread) {
        free(c);
        return NULL;
    }
    CloseHandle(thread);
    return c;
}

int os_chosen(Choice *c, char **paths) {
    int how = (int)InterlockedCompareExchange(&c->how, 0, 0);
    if (!how) return 0;
    if (how == 1) {
        *paths = c->got;
        c->got = NULL;
    }
    let_go(c);
    return how;
}

// As if the person had pressed Cancel.
static BOOL CALLBACK shut(HWND window, LPARAM unused) {
    (void)unused;
    if (IsWindowVisible(window)) PostMessageW(window, WM_CLOSE, 0, 0);
    return TRUE;
}

void os_unchoose(Choice *c) {
    if (!c) return;
    InterlockedExchange(&c->unwanted, 1);
    if (!c->how) EnumThreadWindows(c->thread, shut, 0);
    let_go(c);
}

// ---- Files and folders.

FILE *os_read(const char *path) {
    WCHAR wide[PATH_BYTES];
    FILE *f = widen(path, wide, PATH_BYTES) ? _wfopen(wide, L"rbN") : NULL;
    // "NUL", "CON" and the like open too, and are no file.
    if (f && GetFileType((HANDLE)_get_osfhandle(_fileno(f))) != FILE_TYPE_DISK) {
        fclose(f);
        return NULL;
    }
    return f;
}

FILE *os_new(const char *path) {
    WCHAR wide[PATH_BYTES];
    return widen(path, wide, PATH_BYTES) ? _wfopen(wide, L"wbxN") : NULL;
}

void os_remove(const char *path) {
    WCHAR wide[PATH_BYTES];
    if (widen(path, wide, PATH_BYTES)) DeleteFileW(wide);
}

static bool known(const KNOWNFOLDERID *which, DWORD how, char *out, size_t cap) {
    WCHAR *wide = NULL;
    bool ok = SUCCEEDED(SHGetKnownFolderPath(which, how, NULL, &wide)) && said(wide, out, cap);
    CoTaskMemFree(wide);
    return ok;
}

bool os_home(char *out, size_t cap) { return known(&FOLDERID_Profile, 0, out, cap); }
// Where the person has moved it to, made when it is not there.
bool os_downloads(char *out, size_t cap) { return known(&FOLDERID_Downloads, KF_FLAG_CREATE, out, cap); }

// ---- The Recycle Bin.

// Windows tells what became of a file only to one who watches the operation.
typedef struct {
    IFileOperationProgressSink sink;
    Errand *errand;
    bool kept;  // it is in the bin
} Watch;

static HRESULT STDMETHODCALLTYPE watch_query(IFileOperationProgressSink *s, REFIID id, void **out) {
    if (!IsEqualIID(id, &IID_IUnknown) && !IsEqualIID(id, &IID_IFileOperationProgressSink)) {
        *out = NULL;
        return E_NOINTERFACE;
    }
    *out = s;
    return S_OK;
}
// It lives on its thread's stack, longer than the operation.
static ULONG STDMETHODCALLTYPE watch_held(IFileOperationProgressSink *s) { (void)s; return 1; }

// Windows is asked for no question, and answers its own "delete for good?" with yes: what would not go to the bin is
// stopped here.
static HRESULT STDMETHODCALLTYPE before_delete(IFileOperationProgressSink *s, DWORD flags, IShellItem *item) {
    (void)s;
    (void)item;
    return flags & TSF_DELETE_RECYCLE_IF_POSSIBLE ? S_OK : E_ABORT;
}

static HRESULT STDMETHODCALLTYPE after_delete(IFileOperationProgressSink *s, DWORD flags, IShellItem *item, HRESULT how, IShellItem *in_bin) {
    (void)flags;
    (void)item;
    Watch *w = (Watch *)s;
    if (FAILED(how) || !in_bin) return S_OK;
    w->kept = true;
    WCHAR *wide = NULL;
    if (SUCCEEDED(IShellItem_GetDisplayName(in_bin, SIGDN_FILESYSPATH, &wide))) said(wide, w->errand->at, sizeof w->errand->at);
    CoTaskMemFree(wide);
    return S_OK;
}

// The rest of what it tells, which we have no use for.
static HRESULT STDMETHODCALLTYPE on_start(IFileOperationProgressSink *s) { (void)s; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_finish(IFileOperationProgressSink *s, HRESULT how) { (void)s; (void)how; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_pre_rename(IFileOperationProgressSink *s, DWORD f, IShellItem *i, LPCWSTR n) { (void)s; (void)f; (void)i; (void)n; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_post_rename(IFileOperationProgressSink *s, DWORD f, IShellItem *i, LPCWSTR n, HRESULT h, IShellItem *made) { (void)s; (void)f; (void)i; (void)n; (void)h; (void)made; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_pre_move(IFileOperationProgressSink *s, DWORD f, IShellItem *i, IShellItem *to, LPCWSTR n) { (void)s; (void)f; (void)i; (void)to; (void)n; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_post_move(IFileOperationProgressSink *s, DWORD f, IShellItem *i, IShellItem *to, LPCWSTR n, HRESULT h, IShellItem *made) { (void)s; (void)f; (void)i; (void)to; (void)n; (void)h; (void)made; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_pre_new(IFileOperationProgressSink *s, DWORD f, IShellItem *to, LPCWSTR n) { (void)s; (void)f; (void)to; (void)n; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_post_new(IFileOperationProgressSink *s, DWORD f, IShellItem *to, LPCWSTR n, LPCWSTR like, DWORD is, HRESULT h, IShellItem *made) { (void)s; (void)f; (void)to; (void)n; (void)like; (void)is; (void)h; (void)made; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_progress(IFileOperationProgressSink *s, UINT all, UINT so_far) { (void)s; (void)all; (void)so_far; return S_OK; }
static HRESULT STDMETHODCALLTYPE on_timer(IFileOperationProgressSink *s) { (void)s; return S_OK; }

static IFileOperationProgressSinkVtbl watching = {
    watch_query, watch_held, watch_held, on_start, on_finish, on_pre_rename, on_post_rename, on_pre_move, on_post_move,
    on_pre_move, on_post_move, before_delete, after_delete, on_pre_new, on_post_new, on_progress, on_timer, on_timer, on_timer,
};

// True when the file at `path` is in the bin.
static bool recycle(Errand *e) {
    IFileOperation *op = NULL;
    IShellItem *item = NULL;
    Watch w = { { &watching }, e, false };
    if (SUCCEEDED(CoCreateInstance(&CLSID_FileOperation, NULL, CLSCTX_INPROC_SERVER, &IID_IFileOperation, (void **)&op)) &&
        SUCCEEDED(IFileOperation_SetOperationFlags(op, FOF_ALLOWUNDO | FOF_NO_UI | FOFX_RECYCLEONDELETE | FOFX_EARLYFAILURE)) &&
        SUCCEEDED(SHCreateItemFromParsingName(e->path, NULL, &IID_IShellItem, (void **)&item)) &&
        SUCCEEDED(IFileOperation_DeleteItem(op, item, &w.sink)))
        IFileOperation_PerformOperations(op);
    if (item) IShellItem_Release(item);
    if (op) IFileOperation_Release(op);
    return w.kept;
}

static DWORD WINAPI trashing(void *given) {
    Errand *e = given;
    // A second name for the same file while it moves: should Windows delete it instead, for any reason, it is still
    // there. A drive that can give no second name is refused.
    WCHAR spare[PATH_BYTES + 64];
    swprintf(spare, sizeof spare / sizeof *spare, L"%ls.intra-keep-%lu", e->path, GetCurrentThreadId());
    e->failed = true;
    if (!CreateHardLinkW(spare, e->path, NULL)) return 0;
    if (SUCCEEDED(CoInitializeEx(NULL, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE))) {
        e->failed = !recycle(e);
        CoUninitialize();
    }
    // Gone without being in the bin: it gets its name back.
    if (!e->failed || GetFileAttributesW(e->path) != INVALID_FILE_ATTRIBUTES) DeleteFileW(spare);
    else MoveFileExW(spare, e->path, 0);
    return 0;
}

// Files alone: a folder can have no second name, and nothing asks for one.
Errand *os_trash(const char *path) {
    Errand *e = calloc(1, sizeof *e);
    if (!e) return NULL;
    if (os_absolute(path) && widen(path, e->path, PATH_BYTES)) {
        for (WCHAR *p = e->path; *p; p++)
            if (*p == L'/') *p = L'\\';
        DWORD is = GetFileAttributesW(e->path);
        if (is != INVALID_FILE_ATTRIBUTES && !(is & FILE_ATTRIBUTE_DIRECTORY)) e->thread = CreateThread(NULL, 0, trashing, e, 0, NULL);
    }
    if (e->thread) return e;
    free(e);
    return NULL;
}

// The bin keeps a file as $R<name>, and beside it what it was as $I<name>.
bool os_back(const char *from, const char *to) {
    const char *name = strrchr(from, '/');
    bool in_bin = false;
    for (const char *p = from; !in_bin && *p; p++) in_bin = !_strnicmp(p, "/$Recycle.Bin/", 14);
    WCHAR was[PATH_BYTES], now[PATH_BYTES];
    if (!in_bin || strncmp(name, "/$R", 3) || !os_absolute(to) || !widen(from, was, PATH_BYTES) || !widen(to, now, PATH_BYTES)) return false;
    // With no flag, never over what is there.
    if (!MoveFileExW(was, now, 0)) {
        fprintf(stderr, "intra: could not take it out of the Recycle Bin (error %lu)\n", GetLastError());
        return false;
    }
    WCHAR *note = wcsrchr(was, L'/');
    note[2] = L'I';
    DeleteFileW(was);
    return true;
}
