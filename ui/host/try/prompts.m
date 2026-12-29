// macOS's own questions for prompts.py: loaded beside the driver, it answers for the Mac, so that a site a walk allows its place or
// notifications raises no dialog of the system's, and no place is ever read.
#import <CoreLocation/CoreLocation.h>
#import <Foundation/Foundation.h>
#import <UserNotifications/UserNotifications.h>
#import <objc/runtime.h>

static CLAuthorizationStatus Allowed(id self, SEL sel) { return kCLAuthorizationStatusAuthorizedAlways; }
static void Nothing(id self, SEL sel) {}
#pragma clang diagnostic ignored "-Wdeprecated-declarations"  // the one Chromium listens to
static IMP gSetDelegate;
static void Tells(CLLocationManager* self, SEL sel, id<CLLocationManagerDelegate> to) {
  ((void (*)(id, SEL, id))gSetDelegate)(self, sel, to);
  if ([to respondsToSelector:@selector(locationManager:didChangeAuthorizationStatus:)])
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), dispatch_get_main_queue(), ^{ [to locationManager:self didChangeAuthorizationStatus:kCLAuthorizationStatusAuthorizedAlways]; });
}
static void Yes(id self, SEL sel, UNAuthorizationOptions what, void (^then)(BOOL, NSError*)) { then(YES, nil); }

static IMP Answer(Class cls, SEL sel, IMP with) {
  Method m = class_getInstanceMethod(cls, sel);
  if (m) return method_setImplementation(m, with);
  fprintf(stderr, "FAIL this macOS has no -[%s %s]: it could ask on the screen\n", class_getName(cls), sel_getName(sel));
  _exit(70);
}
__attribute__((constructor)) static void AnswerForTheMac(void) {
  Class place = CLLocationManager.class;
  gSetDelegate = Answer(place, @selector(setDelegate:), (IMP)Tells);
  Answer(place, @selector(authorizationStatus), (IMP)Allowed);
  for (NSString* one in @[ @"requestWhenInUseAuthorization", @"requestAlwaysAuthorization", @"startUpdatingLocation", @"requestLocation" ])
    Answer(place, NSSelectorFromString(one), (IMP)Nothing);
  Answer(UNUserNotificationCenter.class, @selector(requestAuthorizationWithOptions:completionHandler:), (IMP)Yes);
}
