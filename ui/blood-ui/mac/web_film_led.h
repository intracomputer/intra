// A web of a test's own, for web_film_mac.m: names lead where the test says, an address given to one of them leads to its server on this
// Mac, and its certificate counts as one the Mac knows. All else goes the way it went. web_film_test.m builds these in place of the three
// calls, and ui/host/try/web.m puts them under a real app. Nothing that ships knows of them.
#import <Foundation/Foundation.h>
#import <Network/Network.h>
#include <arpa/inet.h>
#include <netdb.h>
#include <stdio.h>
#include <stdlib.h>

// Of the test: `name=address,address;…`, its server's port, its certificate, and where each step is told.
static NSString *led_names(void);
static uint16_t led_port(void);
static SecCertificateRef led_certificate(void);
static void led_says(NSString *line);

int real_getaddrinfo(const char *, const char *, const struct addrinfo *, struct addrinfo **) __asm("_getaddrinfo");
nw_endpoint_t real_endpoint(const struct sockaddr *) __asm("_nw_endpoint_create_address");
void real_server_name(sec_protocol_options_t, const char *) __asm("_sec_protocol_options_set_tls_server_name");

static NSArray<NSString *> *led_to(NSString *host) {
    for (NSString *one in [led_names() componentsSeparatedByString:@";"]) {
        NSArray<NSString *> *halves = [one componentsSeparatedByString:@"="];
        if (halves.count == 2 && [halves[0] isEqualToString:host]) return [halves[1] componentsSeparatedByString:@","];
    }
    return nil;
}

static int led_getaddrinfo(const char *host, const char *service, const struct addrinfo *as, struct addrinfo **out) {
    NSArray<NSString *> *all = host ? led_to(@(host)) : nil;
    if (!all) return real_getaddrinfo(host, service, as, out);
    led_says([NSString stringWithFormat:@"lookup %s", host]);
    struct addrinfo number = {.ai_flags = AI_NUMERICHOST, .ai_socktype = SOCK_STREAM}, *first = NULL, **next = &first;
    for (NSString *at in all) {
        if (real_getaddrinfo(at.UTF8String, service, &number, next) != 0) abort();
        next = &(*next)->ai_next;
    }
    *out = first;
    return 0;
}

// At 8.8.8.8 nobody answers.
static nw_endpoint_t led_endpoint(const struct sockaddr *to) {
    char at[NI_MAXHOST] = "";
    getnameinfo(to, to->sa_len, at, sizeof at, NULL, 0, NI_NUMERICHOST);
    if (![[led_names() componentsSeparatedByCharactersInSet:[NSCharacterSet characterSetWithCharactersInString:@"=,;"]] containsObject:@(at)]) return real_endpoint(to);
    led_says([NSString stringWithFormat:@"goes to %s", at]);
    struct sockaddr_in here = {.sin_len = sizeof here, .sin_family = AF_INET, .sin_port = htons(strcmp(at, "8.8.8.8") == 0 ? 9 : led_port()), .sin_addr.s_addr = htonl(INADDR_LOOPBACK)};
    return real_endpoint((const struct sockaddr *)&here);
}

static void led_server_name(sec_protocol_options_t o, const char *name) {
    real_server_name(o, name);
    if (!name || ![@(name) hasSuffix:@".test"]) return;
    led_says([NSString stringWithFormat:@"asks for the certificate of %s", name]);
    sec_protocol_options_set_verify_block(o, ^(sec_protocol_metadata_t about, sec_trust_t held, sec_protocol_verify_complete_t done) {
        (void)about;
        SecTrustRef trust = sec_trust_copy_ref(held);
        SecTrustSetAnchorCertificates(trust, (__bridge CFArrayRef)@[(__bridge id)led_certificate()]);
        bool good = SecTrustEvaluateWithError(trust, NULL);
        CFRelease(trust);
        done(good);
    }, dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0));
}
