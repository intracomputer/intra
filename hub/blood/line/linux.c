// The Linux half of `Suite`: OpenSSL 3's own primitives under the names mac.swift gives CryptoKit's. Each answers 1, or 0
// when it did not happen; what it wrote then is no answer.
#include <openssl/crypto.h>
#include <openssl/evp.h>
#include <openssl/hmac.h>
#include <stdint.h>

enum { KEY = 32, TAG = 16, NONCE = 12 };

int intra_line_public(const uint8_t *secret, uint8_t *out) {
    size_t n = KEY;
    EVP_PKEY *key = EVP_PKEY_new_raw_private_key(EVP_PKEY_X25519, NULL, secret, KEY);
    int ok = key && EVP_PKEY_get_raw_public_key(key, out, &n) == 1 && n == KEY;
    EVP_PKEY_free(key);
    return ok;
}

int intra_line_new_key(uint8_t *secret) {
    size_t n = KEY;
    EVP_PKEY *key = EVP_PKEY_Q_keygen(NULL, NULL, "X25519");
    int ok = key && EVP_PKEY_get_raw_private_key(key, secret, &n) == 1 && n == KEY;
    EVP_PKEY_free(key);
    return ok;
}

int intra_line_agree(const uint8_t *secret, const uint8_t *with, uint8_t *out) {
    static const uint8_t zeros[KEY];
    size_t n = KEY;
    EVP_PKEY *key = EVP_PKEY_new_raw_private_key(EVP_PKEY_X25519, NULL, secret, KEY);
    EVP_PKEY *peer = EVP_PKEY_new_raw_public_key(EVP_PKEY_X25519, NULL, with, KEY);
    EVP_PKEY_CTX *ctx = key ? EVP_PKEY_CTX_new(key, NULL) : NULL;
    int ok = ctx && peer && EVP_PKEY_derive_init(ctx) == 1 && EVP_PKEY_derive_set_peer(ctx, peer) == 1 &&
             EVP_PKEY_derive(ctx, out, &n) == 1 && n == KEY && CRYPTO_memcmp(out, zeros, KEY) != 0;
    EVP_PKEY_CTX_free(ctx);
    EVP_PKEY_free(peer);
    EVP_PKEY_free(key);
    return ok;
}

/// `out` has room for `n` and the tag, which comes last.
int intra_line_seal(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    int some = 0;
    EVP_CIPHER_CTX *ctx = EVP_CIPHER_CTX_new();
    int ok = ctx && EVP_EncryptInit_ex2(ctx, EVP_aes_256_gcm(), key, nonce, NULL) == 1 &&
             (!ad_n || EVP_EncryptUpdate(ctx, NULL, &some, ad, (int)ad_n) == 1) &&
             (!n || EVP_EncryptUpdate(ctx, out, &some, in, (int)n) == 1) && EVP_EncryptFinal_ex(ctx, out + n, &some) == 1 &&
             EVP_CIPHER_CTX_ctrl(ctx, EVP_CTRL_AEAD_GET_TAG, TAG, out + n) == 1;
    EVP_CIPHER_CTX_free(ctx);
    return ok;
}

/// `n` counts the tag; `out` has room for the rest, and is wiped when the tag is not right.
int intra_line_open(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    int some = 0;
    if (n < TAG) return 0;
    n -= TAG;
    EVP_CIPHER_CTX *ctx = EVP_CIPHER_CTX_new();
    int ok = ctx && EVP_DecryptInit_ex2(ctx, EVP_aes_256_gcm(), key, nonce, NULL) == 1 &&
             (!ad_n || EVP_DecryptUpdate(ctx, NULL, &some, ad, (int)ad_n) == 1) &&
             (!n || EVP_DecryptUpdate(ctx, out, &some, in, (int)n) == 1) &&
             EVP_CIPHER_CTX_ctrl(ctx, EVP_CTRL_AEAD_SET_TAG, TAG, (void *)(in + n)) == 1 &&
             EVP_DecryptFinal_ex(ctx, out + n, &some) == 1;
    EVP_CIPHER_CTX_free(ctx);
    if (!ok) OPENSSL_cleanse(out, n);
    return ok;
}

int intra_line_hash(const uint8_t *in, uint32_t n, uint8_t *out) {
    return EVP_Digest(in, n, out, NULL, EVP_sha256(), NULL) == 1;
}

int intra_line_hmac(const uint8_t *key, uint32_t key_n, const uint8_t *in, uint32_t n, uint8_t *out) {
    unsigned int wrote = 0;
    return HMAC(EVP_sha256(), key, (int)key_n, in, n, out, &wrote) != NULL && wrote == 32;
}
