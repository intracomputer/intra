// The Windows half of `trust`. Random numbers are the system's. Everything that would let somebody or something in is
// not written yet (WINDOWS.md), and answers no. What only macOS has is refused by the Blood before it calls anything, so
// those names only have to link: reaching one ends the hub.
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <windows.h>
#include <sddl.h>
#include <aclapi.h>
#include <bcrypt.h>

/// 0 when all `n` bytes are drawn, as the Mac's answers.
int SecRandomCopyBytes(const void *rnd, size_t n, uint8_t *out) {
    (void)rnd;
    return n <= 0x7fffffff && BCryptGenRandom(NULL, out, (ULONG)n, BCRYPT_USE_SYSTEM_PREFERRED_RNG) == 0 ? 0 : -1;
}

/// 0 when both hold the same, in a time that depends on `n` alone.
int timingsafe_bcmp(const void *a, const void *b, size_t n) {
    const volatile uint8_t *one = a, *other = b;
    uint8_t differs = 0;
    for (size_t i = 0; i < n; i++) differs |= one[i] ^ other[i];
    return differs != 0;
}

// ---- Which file may be started: one only this user, SYSTEM and the Administrators can change or put another beside ----

/// TrustedInstaller, which owns what Windows itself installs.
static const WCHAR installer[] = L"S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464";

struct us {
    PSID installer;
    union {
        TOKEN_USER user;
        unsigned char room[sizeof(TOKEN_USER) + SECURITY_MAX_SID_SIZE];
    } token;
};

/// This user, SYSTEM, the Administrators, TrustedInstaller, and "the owner", who is one of those where it counts.
static int is_trusted(PSID who, const struct us *us) {
    return EqualSid(who, us->token.user.User.Sid) || IsWellKnownSid(who, WinLocalSystemSid)
        || IsWellKnownSid(who, WinBuiltinAdministratorsSid) || IsWellKnownSid(who, WinCreatorOwnerRightsSid)
        || (us->installer && EqualSid(who, us->installer));
}

/// The integrity level of a label: the last part of its SID.
static DWORD level_of(PSID sid) { return *GetSidSubAuthority(sid, (DWORD)*GetSidSubAuthorityCount(sid) - 1); }

/// 0 when `labels` puts the file or folder below medium integrity, where a sandboxed program may change it. No label is
/// medium.
static int is_medium_or_more(PACL labels) {
    for (DWORD i = 0; labels && i < labels->AceCount; i++) {
        SYSTEM_MANDATORY_LABEL_ACE *entry = NULL;
        if (!GetAce(labels, i, (void **)&entry)) return 0;
        if (entry->Header.AceType != SYSTEM_MANDATORY_LABEL_ACE_TYPE || (entry->Header.AceFlags & INHERIT_ONLY_ACE)) continue;
        if (level_of((PSID)&entry->SidStart) < SECURITY_MANDATORY_MEDIUM_RID) return 0;
    }
    return 1;
}

/// 1 when nobody else may change `path`, or, when it is a folder, add to it or take from it. `top`: the volume's root,
/// where adding is let by, as C:\ lets every user add and what is there can't be replaced by it.
static int is_only_ours(const WCHAR *path, int top, const struct us *us) {
    PSID owner = NULL;
    PACL list = NULL, labels = NULL;
    PSECURITY_DESCRIPTOR held = NULL;
    if (GetNamedSecurityInfoW(path, SE_FILE_OBJECT, OWNER_SECURITY_INFORMATION | DACL_SECURITY_INFORMATION | LABEL_SECURITY_INFORMATION,
                              &owner, NULL, &list, &labels, &held) != ERROR_SUCCESS)
        return 0;
    // No list at all lets everybody do everything.
    int ok = owner && list && is_trusted(owner, us) && is_medium_or_more(labels);
    GENERIC_MAPPING files = {FILE_GENERIC_READ, FILE_GENERIC_WRITE, FILE_GENERIC_EXECUTE, FILE_ALL_ACCESS};
    DWORD changes = DELETE | WRITE_DAC | WRITE_OWNER | FILE_DELETE_CHILD;
    if (!top) changes |= FILE_WRITE_DATA | FILE_APPEND_DATA; // FILE_ADD_FILE and FILE_ADD_SUBDIRECTORY in a folder.
    for (DWORD i = 0; ok && i < list->AceCount; i++) {
        ACCESS_ALLOWED_ACE *entry = NULL;
        if (!GetAce(list, i, (void **)&entry)) {
            ok = 0;
            break;
        }
        BYTE type = entry->Header.AceType;
        // What only its children get says nothing of this one.
        if (entry->Header.AceFlags & INHERIT_ONLY_ACE) continue;
        if (type == ACCESS_DENIED_ACE_TYPE || type == ACCESS_DENIED_CALLBACK_ACE_TYPE) continue;
        // A kind not known here may let anybody anything.
        if (type != ACCESS_ALLOWED_ACE_TYPE && type != ACCESS_ALLOWED_CALLBACK_ACE_TYPE) {
            ok = 0;
            break;
        }
        DWORD may = entry->Mask;
        MapGenericMask(&may, &files);
        if ((may & changes) && !is_trusted((PSID)&entry->SidStart, us)) ok = 0;
    }
    LocalFree(held);
    return ok;
}

static int is_reparse_or_gone(const WCHAR *path) {
    DWORD it = GetFileAttributesW(path);
    return it == INVALID_FILE_ATTRIBUTES || (it & FILE_ATTRIBUTE_REPARSE_POINT);
}

/// 1 when every program and library beside `path`, which Windows would load from there first, is ours too.
static int neighbours_are_ours(const WCHAR *path, const struct us *us) {
    WCHAR look[4096];
    size_t folder = (size_t)(wcsrchr(path, L'\\') - path) + 1;
    if (folder + 2 > 4096) return 0;
    memcpy(look, path, folder * sizeof *look);
    wcscpy(look + folder, L"*");
    WIN32_FIND_DATAW one;
    HANDLE all = FindFirstFileW(look, &one);
    if (all == INVALID_HANDLE_VALUE) return 0;
    int ok = 1;
    do {
        size_t n = wcslen(one.cFileName);
        if (n < 4 || (_wcsicmp(one.cFileName + n - 4, L".dll") && _wcsicmp(one.cFileName + n - 4, L".exe"))) continue;
        if (folder + n + 1 > 4096) ok = 0;
        else {
            wcscpy(look + folder, one.cFileName);
            ok = !is_reparse_or_gone(look) && is_only_ours(look, 0, us);
        }
    } while (ok && FindNextFileW(all, &one));
    FindClose(all);
    return ok;
}

/// 1 when `path` is a program only this user, SYSTEM and the Administrators can change: on a local NTFS disk, no part of it
/// a link or a junction, and no folder above it one where others can put another file in its place or beside it.
int intra_trust_owned(const char *path) {
    WCHAR wide[4096], full[4096], volume[8] = L"?:\\", kind[16];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, 4096)) return 0;
    const WCHAR *from = wcsncmp(wide, L"\\\\?\\", 4) == 0 ? wide + 4 : wide;
    DWORD n = GetFullPathNameW(from, 4096, full, NULL);
    // A drive's path only: none on a share, none of a device.
    if (!n || n >= 4096 || full[1] != L':' || full[2] != L'\\') return 0;
    volume[0] = full[0];
    if (GetDriveTypeW(volume) != DRIVE_FIXED) return 0;
    if (!GetVolumeInformationW(volume, NULL, 0, NULL, NULL, NULL, kind, 16) || wcscmp(kind, L"NTFS")) return 0;
    struct us us = {0};
    HANDLE token = NULL;
    DWORD got = 0;
    if (!ConvertStringSidToSidW(installer, &us.installer)) us.installer = NULL;
    int ok = OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token)
        && GetTokenInformation(token, TokenUser, &us.token, sizeof us.token, &got);
    if (token) CloseHandle(token);
    ok = ok && neighbours_are_ours(full, &us);
    // The file, then each folder above it, up to the volume's root.
    while (ok) {
        int top = wcslen(full) <= 3;
        ok = (top || !is_reparse_or_gone(full)) && is_only_ours(full, top, &us);
        if (top) break;
        WCHAR *slash = wcsrchr(full, L'\\');
        // The root keeps its slash.
        if (slash - full <= 2) slash[1] = 0;
        else *slash = 0;
    }
    if (us.installer) LocalFree(us.installer);
    return ok;
}

/// The file held so that nobody writes, renames or removes it until `intra_trust_let_go`; 0 when it can't be.
uint64_t intra_trust_hold(const char *path) {
    WCHAR wide[4096];
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, 4096)) return 0;
    HANDLE it = CreateFileW(wide, GENERIC_READ, FILE_SHARE_READ, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    return it == INVALID_HANDLE_VALUE ? 0 : (uint64_t)(uintptr_t)it;
}

void intra_trust_let_go(uint64_t held) {
    if (held) CloseHandle((HANDLE)(uintptr_t)held);
}

// ---- The hub's own root: closed to programs of low integrity ----

/// Medium integrity, for the folder and everything made in it: nothing below reads, writes or runs it.
static const WCHAR sealed[] = L"S:(ML;OICI;NRNWNX;;;ME)";

/// 1 when `folder` carries that label, as the system reads it back.
static int is_sealed(HANDLE folder) {
    PACL labels = NULL;
    PSECURITY_DESCRIPTOR held = NULL;
    if (GetSecurityInfo(folder, SE_FILE_OBJECT, LABEL_SECURITY_INFORMATION, NULL, NULL, NULL, &labels, &held) != ERROR_SUCCESS)
        return 0;
    int found = 0;
    for (DWORD i = 0; labels && !found && i < labels->AceCount; i++) {
        SYSTEM_MANDATORY_LABEL_ACE *entry = NULL;
        if (!GetAce(labels, i, (void **)&entry)) break;
        BYTE flags = entry->Header.AceFlags;
        DWORD both = SYSTEM_MANDATORY_LABEL_NO_READ_UP | SYSTEM_MANDATORY_LABEL_NO_WRITE_UP;
        found = entry->Header.AceType == SYSTEM_MANDATORY_LABEL_ACE_TYPE && !(flags & INHERIT_ONLY_ACE)
            && (flags & OBJECT_INHERIT_ACE) && (flags & CONTAINER_INHERIT_ACE) && (entry->Mask & both) == both
            && level_of((PSID)&entry->SidStart) >= SECURITY_MANDATORY_MEDIUM_RID;
    }
    LocalFree(held);
    return found;
}

/// Labels `path`, a folder that is there, and reads the label back: 1 when it is on. What is in the folder already takes it
/// too, as the system passes an inherited entry down.
int intra_trust_seal(const char *path) {
    WCHAR wide[4096];
    PSECURITY_DESCRIPTOR made = NULL;
    PACL labels = NULL;
    BOOL there = FALSE, by_default = FALSE;
    if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, path, -1, wide, 4096)) return 0;
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(sealed, SDDL_REVISION_1, &made, NULL)) return 0;
    int ok = 0;
    if (GetSecurityDescriptorSacl(made, &there, &labels, &by_default) && there) {
        // By a handle that may set it: a label asks for WRITE_OWNER.
        HANDLE folder = CreateFileW(wide, READ_CONTROL | WRITE_OWNER, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, NULL,
                                    OPEN_EXISTING, FILE_FLAG_BACKUP_SEMANTICS, NULL);
        if (folder != INVALID_HANDLE_VALUE) {
            ok = SetSecurityInfo(folder, SE_FILE_OBJECT, LABEL_SECURITY_INFORMATION, NULL, NULL, NULL, labels) == ERROR_SUCCESS
                && is_sealed(folder);
            CloseHandle(folder);
        }
    }
    LocalFree(made);
    return ok;
}

// ---- The line's TLS: none is opened ----

void *intra_trust_tls_begin(int fd, const char *host) {
    (void)fd, (void)host;
    return NULL;
}
int intra_trust_tls_shake(void *tls) {
    (void)tls;
    return 0;
}
int intra_trust_tls_read(void *tls, uint8_t *into, int n) {
    (void)tls, (void)into, (void)n;
    return 0;
}
int intra_trust_tls_write(void *tls, const uint8_t *bytes, int n) {
    (void)tls, (void)bytes, (void)n;
    return 0;
}
/// Never 0, which would mean the certificate holds.
int intra_trust_tls_verified(void *tls) {
    (void)tls;
    return 1;
}
void intra_trust_tls_end(void *tls) { (void)tls; }

// ---- A process's program and open files: none is told of ----

int proc_pidpath(int pid, void *out, uint32_t room) {
    (void)pid, (void)out, (void)room;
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
MAC_ONLY(dlsym)
MAC_ONLY(dispatch_retain)
