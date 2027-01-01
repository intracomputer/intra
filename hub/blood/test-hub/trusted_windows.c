// Windows trusts no certificate a test made, and nothing here may tell it to: its own list stays as it is. This connection alone
// trusts the test's, and no other. The shipped hub has no such thing.
#include <windows.h>
#include <wincrypt.h>

void *intra_test_dial(const char *host, const char *port, const unsigned char *der, unsigned long long n) { return NULL; }

// `tls`: a new one of trust/windows.c, whose first field says what it trusts. 0: `der` is no certificate.
int intra_test_trust(void *tls, const unsigned char *der, unsigned n) {
    HCERTSTORE only = CertOpenStore(CERT_STORE_PROV_MEMORY, 0, 0, 0, NULL);
    CERT_CHAIN_ENGINE_CONFIG how = {.cbSize = sizeof how, .hExclusiveRoot = only};
    // Kept until the test's hub ends.
    return only && CertAddEncodedCertificateToStore(only, X509_ASN_ENCODING, der, n, CERT_STORE_ADD_ALWAYS, NULL)
        && CertCreateCertificateChainEngine(&how, (HCERTCHAINENGINE *)tls);
}
