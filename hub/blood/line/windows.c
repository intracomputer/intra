// The Windows half of `Suite` is not written: it would be CNG's (bcrypt.dll), never crypto of our own. Each answers 0, that
// it did not happen, so the line stays shut.
#include <stdint.h>

int intra_line_public(const uint8_t *secret, uint8_t *out) {
    (void)secret, (void)out;
    return 0;
}
int intra_line_new_key(uint8_t *secret) {
    (void)secret;
    return 0;
}
int intra_line_agree(const uint8_t *secret, const uint8_t *with, uint8_t *out) {
    (void)secret, (void)with, (void)out;
    return 0;
}
int intra_line_seal(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    (void)key, (void)nonce, (void)ad, (void)ad_n, (void)in, (void)n, (void)out;
    return 0;
}
int intra_line_open(const uint8_t *key, const uint8_t *nonce, const uint8_t *ad, uint32_t ad_n, const uint8_t *in, uint32_t n,
                    uint8_t *out) {
    (void)key, (void)nonce, (void)ad, (void)ad_n, (void)in, (void)n, (void)out;
    return 0;
}
int intra_line_hash(const uint8_t *in, uint32_t n, uint8_t *out) {
    (void)in, (void)n, (void)out;
    return 0;
}
int intra_line_hmac(const uint8_t *key, uint32_t key_n, const uint8_t *in, uint32_t n, uint8_t *out) {
    (void)key, (void)key_n, (void)in, (void)n, (void)out;
    return 0;
}
