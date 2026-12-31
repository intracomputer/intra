// A Mac that never drew a shader of Intra's own, for characters.py: loaded beside the driver, it changes each of them a little,
// anew in every start, for the Mac keeps what it compiled and a second run would find it all ready.
#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#import <objc/runtime.h>

static IMP gLibrary;
static id<MTLLibrary> Anew(id self, SEL sel, NSString* source, MTLCompileOptions* options, NSError** error) {
  NSString* end = [NSString stringWithFormat:@"clamp(c.a, 0.0f, %.9ff)", 1.0 + (arc4random() % 100000 + 100) * 1e-6];
  source = [source stringByReplacingOccurrencesOfString:@"clamp(c.a, 0.0f, 1.0f)" withString:end];
  return ((id (*)(id, SEL, id, id, NSError**))gLibrary)(self, sel, source, options, error);
}
__attribute__((constructor)) static void NewMac(void) {
  Method m = class_getInstanceMethod(object_getClass(MTLCreateSystemDefaultDevice()), @selector(newLibraryWithSource:options:error:));
  if (m) { gLibrary = method_setImplementation(m, (IMP)Anew); return; }
  fprintf(stderr, "FAIL this macOS compiles a shader another way\n");
  _exit(70);
}
