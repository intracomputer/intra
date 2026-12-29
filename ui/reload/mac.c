// What `./dev ui` needs of the Mac.
//
// Loads what `blood build --emit dylib` made and calls it. An image is never unloaded: what is kept may point into it.
#include <CoreServices/CoreServices.h>
#include <dlfcn.h>
#include <pthread.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

typedef uint64_t Image(uint32_t what, uint64_t kept, uint64_t with, const char *words, size_t len);

uint64_t reload_load(const char *path, size_t len) {
  char at[1024];
  if (len >= sizeof at) return 0;
  memcpy(at, path, len);
  at[len] = 0;
  void *image = dlopen(at, RTLD_NOW | RTLD_LOCAL);
  void *call = image ? dlsym(image, "reload_image") : NULL;
  if (!call) fprintf(stderr, "%s\n", dlerror());
  return (uint64_t)call;
}

uint64_t reload_call(uint64_t image, uint32_t what, uint64_t kept, uint64_t with, const char *words, size_t len) {
  return ((Image *)image)(what, kept, with, words, len);
}

// What was saved in some folders, as the Mac tells it: names, a line each, until they are taken.
static dispatch_semaphore_t gTold;
static pthread_mutex_t gLock = PTHREAD_MUTEX_INITIALIZER;
static char gNames[1 << 16];
static size_t gLen;

static void Told(ConstFSEventStreamRef stream, void *info, size_t n, void *paths, const FSEventStreamEventFlags *flags, const FSEventStreamEventId *ids) {
  pthread_mutex_lock(&gLock);
  for (size_t i = 0; i < n; i++) {
    size_t len = strlen(((char **)paths)[i]);
    if (gLen + len + 1 > sizeof gNames) break;
    memcpy(gNames + gLen, ((char **)paths)[i], len);
    gLen += len;
    gNames[gLen++] = '\n';
  }
  pthread_mutex_unlock(&gLock);
  dispatch_semaphore_signal(gTold);
}

// `folders` a line each.
bool reload_watch(const char *folders, size_t len) {
  gTold = dispatch_semaphore_create(0);
  CFStringRef all = CFStringCreateWithBytes(NULL, (const UInt8 *)folders, (CFIndex)len, kCFStringEncodingUTF8, false);
  CFArrayRef each = CFStringCreateArrayBySeparatingStrings(NULL, all, CFSTR("\n"));
  FSEventStreamRef stream = FSEventStreamCreate(NULL, Told, NULL, each, kFSEventStreamEventIdSinceNow, 0.02, kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagNoDefer);
  CFRelease(each);
  CFRelease(all);
  FSEventStreamSetDispatchQueue(stream, dispatch_queue_create("saved", NULL));
  return FSEventStreamStart(stream);
}

// Takes the names told since the last time, after at most `ms`.
size_t reload_saved(uint32_t ms, char *out, size_t cap) {
  dispatch_semaphore_wait(gTold, dispatch_time(DISPATCH_TIME_NOW, (int64_t)ms * NSEC_PER_MSEC));
  pthread_mutex_lock(&gLock);
  size_t len = gLen <= cap ? gLen : 0;
  memcpy(out, gNames, len);
  gLen = 0;
  pthread_mutex_unlock(&gLock);
  return len;
}
