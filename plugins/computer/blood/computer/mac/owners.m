// Whose a window, a thing in it or an app is, by what macOS knows of the program and by its signature, never by a title.
// Written for Intra: what an agent may use is decided from this alone.

#import "computer_mac.h"
#import <Security/Security.h>
#import <libproc.h>

static NSString *path_of(pid_t pid) {
    char path[PROC_PIDPATHINFO_MAXSIZE] = "";
    return proc_pidpath(pid, path, sizeof path) > 0 ? @(path) : @"";
}

static SecRequirementRef requirement(NSString *words) {
    SecRequirementRef made = NULL;
    SecRequirementCreateWithString((__bridge CFStringRef)words, kSecCSDefaultFlags, &made);
    return made;
}

/// What a signature says, and nothing of one that does not hold. `running` is a program at work, `code` what is on disk.
static NSDictionary *signature_of(SecCodeRef running, SecStaticCodeRef code) {
    static SecRequirementRef by_apple, by_store;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        by_apple = requirement(@"anchor apple");
        by_store = requirement(@"anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.9]");
    });
    OSStatus (^holds)(SecRequirementRef) = ^OSStatus(SecRequirementRef wanted) {
        // Only the program itself: every file of a large app would take seconds.
        return running ? SecCodeCheckValidity(running, kSecCSDefaultFlags, wanted) : SecStaticCodeCheckValidity(code, kSecCSDoNotValidateResources, wanted);
    };
    if (holds(NULL) != errSecSuccess) return @{};
    CFDictionaryRef said = NULL;
    if (SecCodeCopySigningInformation(running ? (SecStaticCodeRef)running : code, kSecCSSigningInformation, &said) != errSecSuccess) return @{};
    NSDictionary *info = CFBridgingRelease(said);
    NSString *name = info[(__bridge NSString *)kSecCodeInfoIdentifier] ?: @"", *team = info[(__bridge NSString *)kSecCodeInfoTeamIdentifier] ?: @"";
    BOOL is_apple = by_apple && holds(by_apple) == errSecSuccess;
    // Apple's own apps from its store are signed as every other there, and only Apple's may be called so.
    if (!is_apple && by_store && [name hasPrefix:@"com.apple."]) is_apple = holds(by_store) == errSecSuccess;
    return @{@"signed_as": name, @"team": team, @"apple": @(is_apple), @"signed": @((BOOL)(is_apple || team.length > 0))};
}

static NSDictionary *signature_at(NSString *path) {
    SecStaticCodeRef code = NULL;
    if (SecStaticCodeCreateWithPath((__bridge CFURLRef)[NSURL fileURLWithPath:path], kSecCSDefaultFlags, &code) != errSecSuccess) return @{};
    NSDictionary *found = signature_of(NULL, code);
    CFRelease(code);
    return found;
}

static NSDictionary *signature_by(pid_t pid) {
    SecCodeRef code = NULL;
    NSDictionary *wanted = @{(__bridge NSString *)kSecGuestAttributePid: @(pid)};
    if (SecCodeCopyGuestWithAttributes(NULL, (__bridge CFDictionaryRef)wanted, kSecCSDefaultFlags, &code) != errSecSuccess) return @{};
    NSDictionary *found = signature_of(code, NULL);
    CFRelease(code);
    return found;
}

/// Whether a program is of Intra: signed by who signed this one, or inside the app this one came in.
static BOOL is_ours(NSString *path, NSString *team) {
    static NSString *own_team, *own_app, *own_path;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        own_team = signature_by(getpid())[@"team"] ?: @"";
        own_path = path_of(getpid());
        NSRange app = [own_path rangeOfString:@".app/"];
        own_app = app.length ? [own_path substringToIndex:NSMaxRange(app) - 1] : @"";
    });
    if (own_team.length && [team isEqual:own_team]) return YES;
    if (own_app.length && ([path isEqual:own_app] || [path hasPrefix:[own_app stringByAppendingString:@"/"]])) return YES;
    return [path isEqual:own_path];
}

static NSDictionary *told(pid_t pid, NSString *name, NSString *bundle, NSString *path, NSString *app, NSDictionary *signature) {
    NSMutableDictionary *owner = [@{
        @"pid": @(pid), @"name": name ?: @"", @"id": bundle ?: @"", @"path": path ?: @"", @"app": app ?: @"",
        @"signed_as": @"", @"team": @"", @"apple": @NO, @"signed": @NO, @"ours": @NO,
    } mutableCopy];
    [owner addEntriesFromDictionary:signature];
    owner[@"ours"] = @(is_ours(path ?: @"", owner[@"team"]) || is_ours(app ?: @"", owner[@"team"]));
    return owner;
}

/// The program with this number. What its signature says is kept for as long as it is the same program, as that takes
/// milliseconds and is asked before each step.
static NSDictionary *by_number(pid_t pid) {
    static NSMutableDictionary<NSNumber *, NSArray *> *kept;
    static NSLock *lock;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ kept = [NSMutableDictionary dictionary]; lock = [NSLock new]; });
    struct proc_bsdinfo info;
    if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof info) != sizeof info) return told(pid, nil, nil, nil, nil, @{});
    NSString *path = path_of(pid);
    NSString *which = [NSString stringWithFormat:@"%llu.%llu %@", info.pbi_start_tvsec, info.pbi_start_tvusec, path];
    [lock lock];
    NSArray *before = kept[@(pid)];
    [lock unlock];
    if ([before[0] isEqual:which]) return before[1];
    NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
    NSDictionary *owner = told(pid, app.localizedName, app.bundleIdentifier, path, app.bundleURL.path, signature_by(pid));
    [lock lock];
    kept[@(pid)] = @[which, owner];
    [lock unlock];
    return owner;
}

/// Whether one program may draw in the window of another: the pages of a web view and the panels that open and save files.
/// Anything else there, such as a field that offers kept passwords, is not the app's.
BOOL bc_draws_for(pid_t window, pid_t thing) {
    if (thing == window) return YES;
    NSDictionary *owner = by_number(thing);
    if (![owner[@"apple"] boolValue]) return NO;
    return [@[@"com.apple.WebKit.WebContent", @"com.apple.appkit.xpc.openAndSavePanelService"] containsObject:owner[@"signed_as"]];
}

NSDictionary *bc_whose_window(uint32_t window) { return by_number(bc_served(window).owner); }

NSDictionary *bc_whose_app(NSString *path) {
    // Its bundle's name is as good, and is that of the one macOS would open.
    if (![path hasPrefix:@"/"]) {
        NSString *found = [NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:path].path;
        if (!found) bc_refuse(@"There is no app %@.", path);
        path = found;
    }
    // A link to an app is that app.
    NSString *real = path.stringByResolvingSymlinksInPath;
    NSBundle *bundle = [NSBundle bundleWithPath:real];
    if (!bundle.executablePath) bc_refuse(@"There is no app at %@.", path);
    NSString *name = [NSFileManager.defaultManager displayNameAtPath:real];
    return told(0, [name hasSuffix:@".app"] ? name.stringByDeletingPathExtension : name, bundle.bundleIdentifier, bundle.executablePath, real, signature_at(real));
}
