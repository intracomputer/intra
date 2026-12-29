// A web of a test's own under a real app, for web.py: loaded beside the driver, it stands in for the three calls web_film_mac.m goes out
// by. $DRIVE_DIR/web says where names lead, a line each: the port, the certificate, the names; and $DRIVE_DIR/web.log is told each step.
#include "web_film_led.h"

static NSArray<NSString *> *led_lines(void) {
    const char *dir = getenv("DRIVE_DIR");
    return !dir ? nil : [[NSString stringWithContentsOfFile:[@(dir) stringByAppendingString:@"/web"] encoding:NSUTF8StringEncoding error:NULL] componentsSeparatedByString:@"\n"];
}
static NSString *led_names(void) { NSArray *all = led_lines(); return all.count > 2 ? all[2] : @""; }
static uint16_t led_port(void) { return (uint16_t)[led_lines()[0] intValue]; }
static SecCertificateRef led_certificate(void) {
    static SecCertificateRef ours;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ ours = SecCertificateCreateWithData(NULL, (__bridge CFDataRef)[NSData dataWithContentsOfFile:led_lines()[1]]); });
    return ours;
}
static void led_says(NSString *line) {
    FILE *to = fopen([@(getenv("DRIVE_DIR")) stringByAppendingString:@"/web.log"].UTF8String, "a");
    if (to) { fprintf(to, "%s\n", line.UTF8String); fclose(to); }
}

__attribute__((used, section("__DATA,__interpose"))) static struct { const void *mine, *theirs; } led[] = {
    {(const void *)led_getaddrinfo, (const void *)getaddrinfo},
    {(const void *)led_endpoint, (const void *)nw_endpoint_create_address},
    {(const void *)led_server_name, (const void *)sec_protocol_options_set_tls_server_name},
};
