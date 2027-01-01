// The Windows half of `main`.
#include <stdlib.h>

/// An empty value takes the name out of the environment.
int unsetenv(const char *name) { return _putenv_s(name, "") == 0 ? 0 : -1; }

#include <windows.h>
#include <initguid.h>
#include <knownfolders.h>
#include <shlobj.h>

/// The local app data of the account this process runs as, in UTF-8: its length, or 0.
int intra_win_local_app_data(unsigned char *out, int room) {
    HANDLE token = NULL;
    PWSTR path = NULL;
    int length = 0;
    // By the account's own token: what the environment says of a profile is whoever's who started this.
    if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY | TOKEN_IMPERSONATE, &token)) return 0;
    if (SHGetKnownFolderPath(&FOLDERID_LocalAppData, KF_FLAG_DEFAULT, token, &path) == S_OK) {
        int made = WideCharToMultiByte(CP_UTF8, 0, path, -1, (char *)out, room, NULL, NULL);
        if (made > 0) length = made - 1;
    }
    CoTaskMemFree(path);
    CloseHandle(token);
    return length;
}
