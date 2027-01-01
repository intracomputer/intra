// The Windows half of `Suite`: Windows' own CNG (bcrypt.dll) under the names mac.swift gives CryptoKit's. Each answers 1, or
// 0 when it did not happen; what it wrote then is no answer.
#include <windows.h>
#include <bcrypt.h>
#include <stdint.h>
#include <string.h>

enum { KEY = 32, TAG = 16, NONCE = 12 };

/// CNG's blobs of a key on a curve: a head, then X and Y, and in a private one the secret.
struct pub_blob {
    BCRYPT_ECCKEY_BLOB head;
    uint8_t x[KEY], y[KEY];
};
struct own_blob {
    struct pub_blob its;
    uint8_t secret[KEY];
};

static int is_zero(const uint8_t *bytes) {
    uint8_t any = 0;
    for (int i = 0; i < KEY; i++) any |= bytes[i];
    return any == 0;
}

/// X25519 of `secret` and the public key `with`, as RFC 7748 decodes both.
static int agreed(const uint8_t *secret, const uint8_t *with, uint8_t *out) {
    BCRYPT_ALG_HANDLE curve = NULL;
    BCRYPT_KEY_HANDLE own = NULL, peer = NULL;
    BCRYPT_SECRET_HANDLE both = NULL;
    ULONG n = 0;
    struct own_blob mine = {{{BCRYPT_ECDH_PRIVATE_GENERIC_MAGIC, KEY}}};
    struct pub_blob theirs = {{BCRYPT_ECDH_PUBLIC_GENERIC_MAGIC, KEY}};
    memcpy(mine.secret, secret, KEY);
    mine.secret[0] &= 248;
    mine.secret[31] = (uint8_t)((mine.secret[31] & 127) | 64);
    memcpy(theirs.x, with, KEY);
    theirs.x[31] &= 127;
    // The secret's own public key is not in the blob, and is not asked for: nothing here reads it.
    int ok = BCryptOpenAlgorithmProvider(&curve, BCRYPT_ECDH_ALGORITHM, NULL, 0) == 0 &&
             BCryptSetProperty(curve, BCRYPT_ECC_CURVE_NAME, (PUCHAR)BCRYPT_ECC_CURVE_25519, sizeof BCRYPT_ECC_CURVE_25519, 0) == 0 &&
             BCryptImportKeyPair(curve, NULL, BCRYPT_ECCPRIVATE_BLOB, &own, (PUCHAR)&mine, sizeof mine, BCRYPT_NO_KEY_VALIDATION) == 0 &&
             BCryptImportKeyPair(curve, NULL, BCRYPT_ECCPUBLIC_BLOB, &peer, (PUCHAR)&theirs, sizeof theirs, BCRYPT_NO_KEY_VALIDATION) == 0 &&
             BCryptSecretAgreement(own, peer, &both, 0) == 0 &&
             BCryptDeriveKey(both, BCRYPT_KDF_RAW_SECRET, NULL, out, KEY, &n, 0) == 0 && n == KEY;
    if (ok) {
        // CNG gives the number big end first; the curve's own order is the other.
        for (int i = 0; i < KEY / 2; i++) {
            uint8_t one = out[i];
            out[i] = out[KEY - 1 - i];
            out[KEY - 1 - i] = one;
        }
    }
    SecureZeroMemory(&mine, sizeof mine);
    if (both) BCryptDestroySecret(both);
    if (peer) BCryptDestroyKey(peer);
    if (own) BCryptDestroyKey(own);
    if (curve) BCryptCloseAlgorithmProvider(curve, 0);
    return ok && !is_zero(out);
}

/// The public key is the secret agreed with the curve's base point (RFC 7748, section 6.1).
int intra_line_public(const uint8_t *secret, uint8_t *out) {
    static const uint8_t base[KEY] = {9};
    return agreed(secret, base, out);
}

int intra_line_new_key(uint8_t *secret) { return BCryptGenRandom(NULL, secret, KEY, BCRYPT_USE_SYSTEM_PREFERRED_RNG) == 0; }

int intra_line_agree(const uint8_t *secret, const uint8_t *with, uint8_t *out) { return agreed(secret, with, out); }

/// AES-256-GCM one way or the other; the tag is written or read at `tag`.
static int gcm(int seals, const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
               uint8_t *out, uint8_t *tag) {
    BCRYPT_KEY_HANDLE it = NULL;
    BCRYPT_AUTHENTICATED_CIPHER_MODE_INFO how;
    ULONG wrote = 0;
    BCRYPT_INIT_AUTH_MODE_INFO(how);
    how.pbNonce = (PUCHAR)nonce;
    how.cbNonce = NONCE;
    how.pbAuthData = ad_n ? (PUCHAR)ad : NULL;
    how.cbAuthData = ad_n;
    how.pbTag = tag;
    how.cbTag = TAG;
    PUCHAR from = n ? (PUCHAR)in : NULL, to = n ? out : NULL;
    int ok = BCryptGenerateSymmetricKey(BCRYPT_AES_GCM_ALG_HANDLE, &it, NULL, 0, (PUCHAR)key, KEY, 0) == 0 &&
             (seals ? BCryptEncrypt(it, from, n, &how, NULL, 0, to, n, &wrote, 0) : BCryptDecrypt(it, from, n, &how, NULL, 0, to, n, &wrote, 0)) == 0 &&
             wrote == n;
    if (it) BCryptDestroyKey(it);
    return ok;
}

/// `out` has room for `n` and the tag, which comes last.
int intra_line_seal(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    return gcm(1, key, nonce, ad, ad_n, in, n, out, out + n);
}

/// `n` counts the tag; `out` has room for the rest, and is wiped when the tag is not right.
int intra_line_open(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    if (n < TAG) return 0;
    n -= TAG;
    int ok = gcm(0, key, nonce, ad, ad_n, in, n, out, (uint8_t *)in + n);
    if (!ok) SecureZeroMemory(out, n);
    return ok;
}

int intra_line_hash(const uint8_t *in, uint32_t n, uint8_t *out) {
    return BCryptHash(BCRYPT_SHA256_ALG_HANDLE, NULL, 0, (PUCHAR)in, n, out, KEY) == 0;
}

int intra_line_hmac(const uint8_t *key, uint32_t key_n, const uint8_t *in, uint32_t n, uint8_t *out) {
    return BCryptHash(BCRYPT_HMAC_SHA256_ALG_HANDLE, (PUCHAR)key, key_n, (PUCHAR)in, n, out, KEY) == 0;
}
