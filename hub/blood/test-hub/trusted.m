// A connection of the Mac's own TLS that trusts one certificate more: the test's. The shipped hub has no such thing.
#import <Network/Network.h>
#import <Security/Security.h>

// 0: `der` is no certificate, or there is no connection.
void *intra_test_dial(const char *host, const char *port, const unsigned char *der, unsigned long n) {
    CFDataRef data = CFDataCreate(NULL, der, (CFIndex)n);
    SecCertificateRef more = SecCertificateCreateWithData(NULL, data);
    CFRelease(data);
    if (!more) return NULL;
    CFArrayRef anchors = CFArrayCreate(NULL, (const void **)&more, 1, &kCFTypeArrayCallBacks);
    CFRelease(more);
    nw_parameters_t parameters = nw_parameters_create_secure_tcp(^(nw_protocol_options_t tls) {
        sec_protocol_options_t options = nw_tls_copy_sec_protocol_options(tls);
        sec_protocol_options_set_min_tls_protocol_version(options, tls_protocol_version_TLSv13);
        sec_protocol_options_set_verify_block(options, ^(sec_protocol_metadata_t _, sec_trust_t shown, sec_protocol_verify_complete_t done) {
            SecTrustRef trust = sec_trust_copy_ref(shown);
            SecTrustSetAnchorCertificates(trust, anchors);
            done(SecTrustEvaluateWithError(trust, NULL));
            CFRelease(trust);
        }, dispatch_get_global_queue(QOS_CLASS_DEFAULT, 0));
        sec_release(options);
    }, NW_PARAMETERS_DEFAULT_CONFIGURATION);
    nw_endpoint_t endpoint = nw_endpoint_create_host(host, port);
    nw_connection_t connection = nw_connection_create(endpoint, parameters);
    nw_release(endpoint);
    nw_release(parameters);
    return connection;
}

// The Mac's line is no socket of ours, so nothing goes by this.
int intra_test_trust(void *tls, const unsigned char *der, unsigned n) { return 0; }
