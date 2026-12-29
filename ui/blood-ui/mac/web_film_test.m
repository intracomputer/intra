// A film of the web, loaded as the player loads it: web_film_test <port> <ca.der> <address> <name=address,address;…>. Built with
// `-D` for the calls of web_film_led.h, so nothing leaves this Mac. It prints what was looked up, where it went and what came of it.
// web_film_test.py runs it.
#include "web_film_led.h"
#include "web_film.h"

static NSString *names;
static uint16_t port;
static SecCertificateRef ours;
static NSString *led_names(void) { return names; }
static uint16_t led_port(void) { return port; }
static SecCertificateRef led_certificate(void) { return ours; }
static void led_says(NSString *line) { puts(line.UTF8String); }

int test_getaddrinfo(const char *host, const char *service, const struct addrinfo *as, struct addrinfo **out) {
    // A name the test does not know is looked up nowhere, and an address in numbers is read.
    if (led_to(@(host))) return led_getaddrinfo(host, service, as, out);
    printf("lookup %s\n", host);
    struct addrinfo number = *as;
    number.ai_flags = AI_NUMERICHOST;
    return real_getaddrinfo(host, service, &number, out);
}
nw_endpoint_t test_endpoint(const struct sockaddr *to) {
    char at[NI_MAXHOST] = "";
    getnameinfo(to, to->sa_len, at, sizeof at, NULL, 0, NI_NUMERICHOST);
    // Where nobody was to go, it does not go either: the row is red by this line.
    if (![names containsString:@(at)]) { printf("goes to %s\n", at); return real_endpoint((const struct sockaddr *)&(struct sockaddr_in){.sin_len = sizeof(struct sockaddr_in), .sin_family = AF_INET, .sin_port = htons(9), .sin_addr.s_addr = htonl(INADDR_LOOPBACK)}); }
    return led_endpoint(to);
}
void test_server_name(sec_protocol_options_t o, const char *name) { led_server_name(o, name); }

// One request as the player makes it, for ten bytes from `from`.
@interface Asked : NSObject
@property long long requestedOffset;
@property bool finished, well;
@end
@implementation Asked
- (NSURLRequest *)request { return [NSURLRequest requestWithURL:[NSURL URLWithString:@"intra-film://film/"]]; }
- (Asked *)dataRequest { return self; }
- (id)contentInformationRequest { return nil; }
- (NSInteger)requestedLength { return 10; }
- (BOOL)requestsAllDataToEndOfResource { return NO; }
- (BOOL)isCancelled { return NO; }
- (BOOL)isFinished { return self.finished; }
- (void)respondWithData:(NSData *)data { (void)data; }
- (void)finishLoading { self.finished = self.well = true; }
- (void)finishLoadingWithError:(NSError *)error { (void)error; self.finished = true; }
@end

static Asked *asks(UiWebFilm *film, long long from) {
    Asked *one = [Asked new];
    one.requestedOffset = from;
    dispatch_sync(film.asset.resourceLoader.delegateQueue, ^{ [film resourceLoader:film.asset.resourceLoader shouldWaitForLoadingOfRequestedResource:(AVAssetResourceLoadingRequest *)(id)one]; });
    return one;
}

static void ends(UiWebFilm *film, Asked *one, const char *what) {
    for (int i = 0; i < 800 && !one.finished; i++) usleep(10000);
    dispatch_sync(film.asset.resourceLoader.delegateQueue, ^{});
    printf("%s %s, %s\n", what, !one.finished ? "never ends" : one.well ? "comes" : "fails", film.lost ? "lost" : "not lost");
}

// Two askings at once, of which the server refuses the first.
static void two(UiWebFilm *film) {
    Asked *later = asks(film, 100), *start = asks(film, 0);
    ends(film, start, "the start");
    ends(film, later, "the rest");
}

// Asked again after each that is refused, as the player does.
static void again(UiWebFilm *film) {
    for (int i = 0; i < 3; i++) {
        Asked *one = asks(film, i * 100);
        printf("asked, %s\n", film.lost ? "lost" : "not lost");
        ends(film, one, "it");
    }
    asks(film, 300);
    [film moved];
    dispatch_sync(film.asset.resourceLoader.delegateQueue, ^{});
    printf("moved, %s\n", film.lost ? "lost" : "not lost");
}

int main(int argc, char **argv) {
    if (argc < 5) return 64;
    setvbuf(stdout, NULL, _IOLBF, 0);
    @autoreleasepool {
        port = (uint16_t)atoi(argv[1]);
        ours = SecCertificateCreateWithData(NULL, (__bridge CFDataRef)[NSData dataWithContentsOfFile:@(argv[2])]);
        names = @(argv[4]);
        if (!ours) return 65;
        UiWebFilm *film = [[UiWebFilm alloc] initWithAddress:@(argv[3])];
        if (!film) { puts("refused as written"); return 0; }
        if (argc > 5) { if (strcmp(argv[5], "two") == 0) two(film); else again(film); [film close]; return 0; }
        dispatch_semaphore_t came = dispatch_semaphore_create(0);
        [film.asset loadValuesAsynchronouslyForKeys:@[@"duration", @"tracks"] completionHandler:^{ dispatch_semaphore_signal(came); }];
        if (dispatch_semaphore_wait(came, dispatch_time(DISPATCH_TIME_NOW, 8 * (int64_t)NSEC_PER_SEC))) { puts("nothing came"); return 0; }
        if ([film.asset statusOfValueForKey:@"duration" error:NULL] != AVKeyValueStatusLoaded) { puts("refused"); return 0; }
        AVAssetImageGenerator *from = [AVAssetImageGenerator assetImageGeneratorWithAsset:film.asset];
        CGImageRef still = [from copyCGImageAtTime:CMTimeMakeWithSeconds(0.4, 600) actualTime:NULL error:NULL];
        printf("plays %.1f s, %zu by %zu\n", CMTimeGetSeconds(film.asset.duration), CGImageGetWidth(still), CGImageGetHeight(still));
        if (still) CGImageRelease(still);
        [film close];
    }
    return 0;
}
