// The Linux half of what `files` asks the system for. PDF pictures are the Mac's alone (pdf.blood says so before it
// calls anything), so CoreFoundation's and CoreGraphics' names only have to link: reaching one ends the program.
#define _GNU_SOURCE
#include <errno.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/xattr.h>

#define MAC_ONLY(name) void name(void) { abort(); }
MAC_ONLY(CFRelease)
MAC_ONLY(CFStringCreateWithCString)
MAC_ONLY(CFURLCreateFromFileSystemRepresentation)
MAC_ONLY(CGBitmapContextCreate)
MAC_ONLY(CGBitmapContextCreateImage)
MAC_ONLY(CGColorSpaceCreateDeviceRGB)
MAC_ONLY(CGContextConcatCTM)
MAC_ONLY(CGContextDrawPDFPage)
MAC_ONLY(CGContextFillRect)
MAC_ONLY(CGContextScaleCTM)
MAC_ONLY(CGContextSetRGBFillColor)
MAC_ONLY(CGImageDestinationAddImage)
MAC_ONLY(CGImageDestinationCreateWithURL)
MAC_ONLY(CGImageDestinationFinalize)
MAC_ONLY(CGPDFDocumentCreateWithURL)
MAC_ONLY(CGPDFDocumentGetNumberOfPages)
MAC_ONLY(CGPDFDocumentGetPage)
MAC_ONLY(CGPDFPageGetBoxRect)
MAC_ONLY(CGPDFPageGetDrawingTransform)
MAC_ONLY(CGPDFPageGetRotationAngle)

/// What a file carries beside its bytes: its extended attributes, its ACL among them. The one way write.blood asks.
int fcopyfile(int from, int to, void *state, uint32_t what) {
    (void)state;
    (void)what;
    char names[65536], value[65536];
    ssize_t n = flistxattr(from, names, sizeof names);
    if (n < 0) return errno == ENOTSUP ? 0 : -1;
    int bad = 0;
    for (char *name = names; name < names + n; name += strlen(name) + 1) {
        ssize_t size = fgetxattr(from, name, value, sizeof value);
        if (size < 0 || fsetxattr(to, name, value, (size_t)size, 0) != 0) bad = -1;
    }
    return bad;
}
