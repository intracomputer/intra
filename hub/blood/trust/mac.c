// linux.c has these. No Mac calls them, but a build that leaves nothing out, a test's, wants their names.
#include <stdlib.h>

void intra_trust_tls_begin(void) { abort(); }
void intra_trust_tls_end(void) { abort(); }
void intra_trust_tls_read(void) { abort(); }
void intra_trust_tls_shake(void) { abort(); }
void intra_trust_tls_verified(void) { abort(); }
void intra_trust_tls_write(void) { abort(); }
