// The Windows half of `trust` (WINDOWS.md). Random numbers, TLS and sealed secrets are the system's own. What only macOS has is refused by the Blood before it calls anything, so
// those names only have to link: reaching one ends the hub.
#define SECURITY_WIN32
#define SCHANNEL_USE_BLACKLISTS
// How long it may ask online.
#define CERT_CHAIN_PARA_HAS_EXTRA_FIELDS
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <winsock2.h>
#include <windows.h>
#include <sddl.h>
#include <aclapi.h>
#include <bcrypt.h>
#include <wincrypt.h>
#include <dpapi.h>
#include <subauth.h>
#include <schannel.h>
#include <security.h>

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

/// 1 when each folder beside `path` named as a version (Chromium keeps its libraries in one) holds only libraries that are ours, and
/// is ours itself.
static int versions_are_ours(const WCHAR *path, const struct us *us) {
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
        if (!(one.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) || one.cFileName[0] < L'0' || one.cFileName[0] > L'9') continue;
        if (folder + n + 3 > 4096) {
            ok = 0;
            break;
        }
        wcscpy(look + folder, one.cFileName);
        ok = !is_reparse_or_gone(look) && is_only_ours(look, 0, us);
        wcscat(look, L"\\*");
        ok = ok && neighbours_are_ours(look, us);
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
    ok = ok && neighbours_are_ours(full, &us) && versions_are_ours(full, &us);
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

// ---- The line's TLS (line_tls.blood): a client of TLS 1.3, by Windows' own Schannel, over a socket that doesn't block ----

enum { WANT_READ = -1, WANT_WRITE = -2, RECORD_ROOM = 65536 };

struct tls {
    /// NULL, which is what this user's Windows trusts. First, as a test's hub sets another there (test-hub/trusted.c).
    HCERTCHAINENGINE trusts;
    SOCKET socket;
    CredHandle credentials;
    CtxtHandle context;
    int has_credentials, has_context, is_up;
    /// Why the certificate is refused; 0 when it holds, or wasn't seen.
    LONG refused;
    WCHAR host[256];
    SecPkgContext_StreamSizes sizes;
    /// What came and is not read yet: first what is decrypted, `clear_n` at `clear`, then what isn't, `sealed_n` at `sealed`.
    uint8_t *in;
    DWORD clear, clear_n, sealed, sealed_n;
    /// Records on their way out, `out_n` of which the socket took `out_at`.
    uint8_t *out;
    DWORD out_n, out_at, out_room;
    /// How much of the caller's is in them, to be told once they are gone.
    int owed;
};

void intra_trust_tls_end(struct tls *tls);

/// A connection that trusts what this user's Windows trusts, for `host` alone; 0 with none.
struct tls *intra_trust_tls_begin(uint64_t socket, const char *host) {
    // Without a name no name would be checked.
    if (!*host) return NULL;
    struct tls *tls = calloc(1, sizeof *tls);
    if (!tls) return NULL;
    tls->socket = (SOCKET)socket;
    tls->in = malloc(RECORD_ROOM);
    // All but TLS 1.3 is off. The certificate is checked here, by `certificate_holds`, before anything of ours is sealed.
    TLS_PARAMETERS only = {.grbitDisabledProtocols = (DWORD)~SP_PROT_TLS1_3_CLIENT};
    SCH_CREDENTIALS how = {
        .dwVersion = SCH_CREDENTIALS_VERSION,
        .dwFlags = SCH_CRED_MANUAL_CRED_VALIDATION | SCH_CRED_NO_DEFAULT_CREDS | SCH_USE_STRONG_CRYPTO,
        .cTlsParameters = 1,
        .pTlsParameters = &only,
    };
    tls->has_credentials = AcquireCredentialsHandleW(NULL, (WCHAR *)UNISP_NAME_W, SECPKG_CRED_OUTBOUND, NULL, &how, NULL, NULL, &tls->credentials, NULL) == SEC_E_OK;
    if (!tls->in || !tls->has_credentials || !MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, host, -1, tls->host, 256)) {
        intra_trust_tls_end(tls);
        return NULL;
    }
    return tls;
}

/// Room for `n` more bytes to send; NULL with none.
static uint8_t *room_out(struct tls *tls, DWORD n) {
    if (tls->out_n + n > tls->out_room) {
        uint8_t *more = realloc(tls->out, tls->out_n + n);
        if (!more) return NULL;
        tls->out = more;
        tls->out_room = tls->out_n + n;
    }
    return tls->out + tls->out_n;
}

/// 1: all that was on its way is gone. WANT_WRITE, or 0: it broke.
static int flushed(struct tls *tls) {
    while (tls->out_at < tls->out_n) {
        int n = send(tls->socket, (const char *)tls->out + tls->out_at, (int)(tls->out_n - tls->out_at), 0);
        if (n < 0) return WSAGetLastError() == WSAEWOULDBLOCK ? WANT_WRITE : 0;
        tls->out_at += (DWORD)n;
    }
    tls->out_at = tls->out_n = 0;
    return 1;
}

/// 1: more came. WANT_READ, or 0: it is over, or a record is longer than any may be.
static int came(struct tls *tls) {
    if (tls->sealed && !tls->clear_n) {
        memmove(tls->in, tls->in + tls->sealed, tls->sealed_n);
        tls->sealed = 0;
    }
    DWORD end = tls->sealed + tls->sealed_n;
    if (end == RECORD_ROOM) return 0;
    int n = recv(tls->socket, (char *)tls->in + end, (int)(RECORD_ROOM - end), 0);
    if (n < 0) return WSAGetLastError() == WSAEWOULDBLOCK ? WANT_READ : 0;
    tls->sealed_n += (DWORD)n;
    return n > 0;
}

/// How long all questions of whether a certificate was taken back may take. Windows keeps the answers.
enum { REVOKED_MS = 1000 };

/// Whether the other side's certificate leads to one this user's Windows trusts, wasn't taken back, is for servers, and has the name.
static int certificate_holds(struct tls *tls) {
    const CERT_CONTEXT *its = NULL;
    const CERT_CHAIN_CONTEXT *chain = NULL;
    LPSTR servers[] = {(LPSTR)szOID_PKIX_KP_SERVER_AUTH};
    CERT_CHAIN_PARA want = {.cbSize = sizeof want, .RequestedUsage = {USAGE_MATCH_TYPE_AND, {1, servers}}, .dwUrlRetrievalTimeout = REVOKED_MS};
    SSL_EXTRA_CERT_CHAIN_POLICY_PARA named = {.cbSize = sizeof named, .dwAuthType = AUTHTYPE_SERVER, .pwszServerName = tls->host};
    // Nobody there to say whether it was taken back, or not in time: that alone keeps nobody off the line.
    CERT_CHAIN_POLICY_PARA asked = {.cbSize = sizeof asked, .dwFlags = CERT_CHAIN_POLICY_IGNORE_ALL_REV_UNKNOWN_FLAGS, .pvExtraPolicyPara = &named};
    CERT_CHAIN_POLICY_STATUS said = {.cbSize = sizeof said};
    tls->refused = (LONG)CERT_E_UNTRUSTEDROOT;
    if (QueryContextAttributesW(&tls->context, SECPKG_ATTR_REMOTE_CERT_CONTEXT, &its) == SEC_E_OK && its
        && CertGetCertificateChain(tls->trusts, its, NULL, its->hCertStore, &want, CERT_CHAIN_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT | CERT_CHAIN_REVOCATION_ACCUMULATIVE_TIMEOUT, NULL, &chain)
        && CertVerifyCertificateChainPolicy(CERT_CHAIN_POLICY_SSL, chain, &asked, &said))
        tls->refused = (LONG)said.dwError;
    if (chain) CertFreeCertificateChain(chain);
    if (its) CertFreeCertificateContext(its);
    return tls->refused == 0;
}

/// One step of the handshake, or of what a server says after it (a new key, a ticket), on what came. What it answers is put
/// on its way, a last one only once the certificate holds.
static SECURITY_STATUS stepped(struct tls *tls) {
    SecBuffer from[2] = {{tls->sealed_n, SECBUFFER_TOKEN, tls->in + tls->sealed}, {0, SECBUFFER_EMPTY, NULL}};
    SecBuffer to[1] = {{0, SECBUFFER_TOKEN, NULL}};
    SecBufferDesc gives = {SECBUFFER_VERSION, 2, from}, takes = {SECBUFFER_VERSION, 1, to};
    ULONG asks = ISC_REQ_SEQUENCE_DETECT | ISC_REQ_REPLAY_DETECT | ISC_REQ_CONFIDENTIALITY | ISC_REQ_ALLOCATE_MEMORY | ISC_REQ_STREAM
               | ISC_REQ_MANUAL_CRED_VALIDATION | ISC_REQ_USE_SUPPLIED_CREDS;
    ULONG got = 0;
    SECURITY_STATUS said = InitializeSecurityContextW(&tls->credentials, tls->has_context ? &tls->context : NULL, tls->host, asks, 0, 0,
                                                      tls->has_context ? &gives : NULL, 0, &tls->context, &takes, &got, NULL);
    if (said == SEC_E_OK || said == SEC_I_CONTINUE_NEEDED) {
        if (tls->has_context) {
            DWORD left = from[1].BufferType == SECBUFFER_EXTRA ? from[1].cbBuffer : 0;
            tls->sealed += tls->sealed_n - left;
            tls->sealed_n = left;
        }
        tls->has_context = 1;
        if (said == SEC_E_OK && !tls->is_up) {
            SecPkgContext_ConnectionInfo is;
            if (!certificate_holds(tls)) said = SEC_E_UNTRUSTED_ROOT;
            else if (QueryContextAttributesW(&tls->context, SECPKG_ATTR_CONNECTION_INFO, &is) != SEC_E_OK || is.dwProtocol != SP_PROT_TLS1_3_CLIENT)
                said = SEC_E_UNSUPPORTED_FUNCTION;
        }
        if ((said == SEC_E_OK || said == SEC_I_CONTINUE_NEEDED) && to[0].cbBuffer) {
            uint8_t *at = room_out(tls, to[0].cbBuffer);
            if (at) {
                memcpy(at, to[0].pvBuffer, to[0].cbBuffer);
                tls->out_n += to[0].cbBuffer;
            } else said = SEC_E_INSUFFICIENT_MEMORY;
        }
    }
    if (to[0].pvBuffer) FreeContextBuffer(to[0].pvBuffer);
    return said;
}

int intra_trust_tls_shake(struct tls *tls) {
    for (;;) {
        int gone = flushed(tls);
        if (gone != 1 || tls->is_up) return gone;
        SECURITY_STATUS said = tls->has_context && !tls->sealed_n ? SEC_E_INCOMPLETE_MESSAGE : stepped(tls);
        if (said == SEC_E_INCOMPLETE_MESSAGE) {
            int more = came(tls);
            if (more != 1) return more;
        } else if (said == SEC_E_OK) {
            tls->is_up = QueryContextAttributesW(&tls->context, SECPKG_ATTR_STREAM_SIZES, &tls->sizes) == SEC_E_OK;
            if (!tls->is_up) return 0;
        } else if (said != SEC_I_CONTINUE_NEEDED) return 0;
    }
}

int intra_trust_tls_read(struct tls *tls, uint8_t *into, int n) {
    if (n <= 0) return 0;
    while (!tls->clear_n) {
        // Each new key of theirs is answered with one of ours: with this much of it on its way, nothing more is read before it is gone.
        if (tls->out_n > RECORD_ROOM) {
            int gone = flushed(tls);
            if (gone != 1) return gone;
        }
        SECURITY_STATUS said = SEC_E_INCOMPLETE_MESSAGE;
        SecBuffer all[4] = {{tls->sealed_n, SECBUFFER_DATA, tls->in + tls->sealed}, {0, SECBUFFER_EMPTY, NULL}, {0, SECBUFFER_EMPTY, NULL}, {0, SECBUFFER_EMPTY, NULL}};
        SecBufferDesc record = {SECBUFFER_VERSION, 4, all};
        if (tls->sealed_n) said = DecryptMessage(&tls->context, &record, 0, NULL);
        if (said == SEC_E_INCOMPLETE_MESSAGE) {
            // An answer to a new key goes out here when nothing of ours does.
            int gone = flushed(tls);
            if (gone == 0) return 0;
            int more = came(tls);
            if (more == 1) continue;
            return more == WANT_READ && gone == WANT_WRITE ? WANT_WRITE : more;
        }
        // SEC_I_CONTEXT_EXPIRED, that the other side is done, is an end as any other.
        if (said != SEC_E_OK && said != SEC_I_RENEGOTIATE) return 0;
        DWORD left = 0;
        for (int i = 0; i < 4; i++) {
            if (all[i].BufferType == SECBUFFER_DATA && all[i].cbBuffer) {
                tls->clear = (DWORD)((uint8_t *)all[i].pvBuffer - tls->in);
                tls->clear_n = all[i].cbBuffer;
            }
            if (all[i].BufferType == SECBUFFER_EXTRA) left = all[i].cbBuffer;
        }
        tls->sealed += tls->sealed_n - left;
        tls->sealed_n = left;
        // Not the person's words but the server's own, after the handshake.
        if (said == SEC_I_RENEGOTIATE && (!left || stepped(tls) != SEC_E_OK)) return 0;
    }
    DWORD some = tls->clear_n < (DWORD)n ? tls->clear_n : (DWORD)n;
    memcpy(into, tls->in + tls->clear, some);
    tls->clear += some;
    tls->clear_n -= some;
    return (int)some;
}

/// As OpenSSL's: after WANT_WRITE it is called with the same bytes again.
int intra_trust_tls_write(struct tls *tls, const uint8_t *bytes, int n) {
    if (n <= 0) return 0;
    int gone = flushed(tls);
    if (gone != 1) return gone;
    if (!tls->owed) {
        DWORD some = (DWORD)n < tls->sizes.cbMaximumMessage ? (DWORD)n : tls->sizes.cbMaximumMessage;
        uint8_t *at = room_out(tls, tls->sizes.cbHeader + some + tls->sizes.cbTrailer);
        if (!at) return 0;
        memcpy(at + tls->sizes.cbHeader, bytes, some);
        SecBuffer all[4] = {{tls->sizes.cbHeader, SECBUFFER_STREAM_HEADER, at},
                            {some, SECBUFFER_DATA, at + tls->sizes.cbHeader},
                            {tls->sizes.cbTrailer, SECBUFFER_STREAM_TRAILER, at + tls->sizes.cbHeader + some},
                            {0, SECBUFFER_EMPTY, NULL}};
        SecBufferDesc record = {SECBUFFER_VERSION, 4, all};
        if (EncryptMessage(&tls->context, 0, &record, 0) != SEC_E_OK) return 0;
        tls->out_n += all[0].cbBuffer + all[1].cbBuffer + all[2].cbBuffer;
        tls->owed = (int)some;
        gone = flushed(tls);
        if (gone != 1) return gone;
    }
    int told = tls->owed;
    tls->owed = 0;
    return told;
}

/// 0: the certificate holds, or none was seen.
int intra_trust_tls_verified(struct tls *tls) { return (int)tls->refused; }

void intra_trust_tls_end(struct tls *tls) {
    if (tls->is_up) {
        DWORD over = SCHANNEL_SHUTDOWN;
        SecBuffer one = {sizeof over, SECBUFFER_TOKEN, &over};
        SecBufferDesc said = {SECBUFFER_VERSION, 1, &one};
        tls->sealed_n = 0;
        if (ApplyControlToken(&tls->context, &said) == SEC_E_OK) {
            stepped(tls);
            flushed(tls);
        }
    }
    if (tls->has_context) DeleteSecurityContext(&tls->context);
    if (tls->has_credentials) FreeCredentialsHandle(&tls->credentials);
    if (tls->in) SecureZeroMemory(tls->in, RECORD_ROOM);
    free(tls->in);
    free(tls->out);
    free(tls);
}

// ---- What the hub keeps that nobody else may read (secrets.blood): sealed by DPAPI for this Windows user ----

/// Said to Windows with each, and needed to open it: a secret kept under one name opens under no other.
static DATA_BLOB named(const char *name) { return (DATA_BLOB){(DWORD)strlen(name), (BYTE *)name}; }

/// Copies what DPAPI made to `out`. How many bytes, 0 when they don't fit.
static int taken(DATA_BLOB made, uint8_t *out, uint32_t room) {
    int n = made.cbData <= room ? (int)made.cbData : 0;
    memcpy(out, made.pbData, (size_t)n);
    SecureZeroMemory(made.pbData, made.cbData);
    LocalFree(made.pbData);
    return n;
}

/// Seals `n` bytes into `out`: how many, or 0 when it did not happen.
int intra_trust_protect(const char *name, const uint8_t *bytes, uint32_t n, uint8_t *out, uint32_t room) {
    DATA_BLOB in = {n, (BYTE *)bytes}, its = named(name), made;
    return CryptProtectData(&in, L"Intra", &its, NULL, NULL, CRYPTPROTECT_UI_FORBIDDEN, &made) ? taken(made, out, room) : 0;
}

/// The other way. 0: it is no secret of this user's under this name.
int intra_trust_unprotect(const char *name, const uint8_t *bytes, uint32_t n, uint8_t *out, uint32_t room) {
    DATA_BLOB in = {n, (BYTE *)bytes}, its = named(name), made;
    return CryptUnprotectData(&in, NULL, &its, NULL, NULL, CRYPTPROTECT_UI_FORBIDDEN, &made) ? taken(made, out, room) : 0;
}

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
