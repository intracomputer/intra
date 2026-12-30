// OpenSSL takes the test's certificate from SSL_CERT_FILE, so on Linux nothing dials by this.
void *intra_test_dial(const char *host, const char *port, const unsigned char *der, unsigned long n) { return 0; }
