// Who started this program, by the kernel's own token of it: neither a number that is given out again nor a file that is
// put in another's place says so.

#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <mach/mach.h>
#import <pwd.h>
#import <sys/socket.h>
#import <sys/sysctl.h>
#import <sys/un.h>
#import <unistd.h>

extern int csops_audittoken(pid_t pid, unsigned int what, void *out, size_t length, audit_token_t *token);

/// The process number in a token: its sixth word (`audit_token_to_pid`, whose library would be linked for this alone).
static pid_t pid_of(const uint32_t token[8]) { return (pid_t)token[5]; }

/// The token of the program that started this one. False when there is none any more.
bool computer_mac_parent(uint32_t token[8]) {
    mach_port_t port = MACH_PORT_NULL;
    if (getppid() <= 1 || task_name_for_pid(mach_task_self(), getppid(), &port) != KERN_SUCCESS) return false;
    mach_msg_type_number_t count = TASK_AUDIT_TOKEN_COUNT;
    kern_return_t said = task_info(port, TASK_AUDIT_TOKEN, (task_info_t)token, &count);
    mach_port_deallocate(mach_task_self(), port);
    return said == KERN_SUCCESS && pid_of(token) == getppid();
}

/// The token of whoever is at the other end of a connection.
bool computer_mac_peer(int32_t socket, uint32_t token[8]) {
    socklen_t length = sizeof(audit_token_t);
    return getsockopt(socket, SOL_LOCAL, LOCAL_PEERTOKEN, token, &length) == 0 && length == sizeof(audit_token_t);
}

/// Whether the code that runs under a token meets a requirement, and what the kernel says of it (CS_OPS_STATUS).
bool computer_mac_meets(uint32_t token[8], const uint8_t *words, size_t length, uint32_t *status) {
    if (csops_audittoken(pid_of(token), 0, status, sizeof *status, (audit_token_t *)token) != 0) return false;
    NSString *text = [[NSString alloc] initWithBytes:words length:length encoding:NSUTF8StringEncoding];
    NSDictionary *wanted = @{(__bridge NSString *)kSecGuestAttributeAudit: [NSData dataWithBytes:token length:sizeof(audit_token_t)]};
    SecRequirementRef requirement = NULL;
    SecCodeRef code = NULL;
    bool holds = SecRequirementCreateWithString((__bridge CFStringRef)text, kSecCSDefaultFlags, &requirement) == errSecSuccess
        && SecCodeCopyGuestWithAttributes(NULL, (__bridge CFDictionaryRef)wanted, kSecCSDefaultFlags, &code) == errSecSuccess
        && SecCodeCheckValidity(code, kSecCSDefaultFlags, requirement) == errSecSuccess;
    if (requirement) CFRelease(requirement);
    if (code) CFRelease(code);
    return holds;
}

/// What the program under a token was started with, as KERN_PROCARGS2 has it. How long that is, or 0.
size_t computer_mac_told(uint32_t token[8], uint8_t *out, size_t length) {
    int name[] = {CTL_KERN, KERN_PROCARGS2, pid_of(token)};
    return sysctl(name, 3, out, &length, NULL, 0) == 0 ? length : 0;
}

/// The team that signed this program, and the person's home as the Mac has it, whatever HOME says. How long, or 0.
size_t computer_mac_team(uint8_t *out, size_t length) {
    SecCodeRef code = NULL;
    CFDictionaryRef told = NULL;
    NSString *team = nil;
    if (SecCodeCopySelf(kSecCSDefaultFlags, &code) == errSecSuccess && SecCodeCopySigningInformation(code, kSecCSSigningInformation, &told) == errSecSuccess)
        team = ((__bridge NSDictionary *)told)[(__bridge NSString *)kSecCodeInfoTeamIdentifier];
    if (told) CFRelease(told);
    if (code) CFRelease(code);
    NSData *bytes = [team dataUsingEncoding:NSUTF8StringEncoding];
    if (bytes.length > length) return 0;
    [bytes getBytes:out length:length];
    return bytes.length;
}

size_t computer_mac_home(uint8_t *out, size_t length) {
    struct passwd *person = getpwuid(getuid());
    size_t long_as = person && person->pw_dir ? strlen(person->pw_dir) : 0;
    if (long_as > length) return 0;
    if (long_as) memcpy(out, person->pw_dir, long_as);
    return long_as;
}
