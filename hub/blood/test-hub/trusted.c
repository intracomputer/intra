// OpenSSL takes the test's certificate from SSL_CERT_FILE, so on Linux nothing goes by these.
void *intra_test_dial(const char *host, const char *port, const unsigned char *der, unsigned long n) { return 0; }
int intra_test_trust(void *tls, const unsigned char *der, unsigned n) { return 0; }
