"""blood-size.py <folder>: "<MB it holds> <MB that deleting it gives back>" (scripts/blood.sh, trim). The two differ where files are clones:
a store that began as another checkout's shares its blocks with that one, and `du` counts them for both. Where the disk does not tell (Linux),
the second is the first."""

import ctypes
import os
import struct
import sys

libc = ctypes.CDLL(None) if sys.platform == "darwin" else None


class Asked(ctypes.Structure):
    """struct attrlist"""

    _fields_ = [("count", ctypes.c_ushort), ("reserved", ctypes.c_uint16)] + [(k, ctypes.c_uint32) for k in ("common", "volume", "folder", "file", "fork")]


PRIVATE = Asked(5, 0, 0, 0, 0, 0, 0x8)  # ATTR_CMNEXT_PRIVATESIZE


def own(path, held):
    if not libc:
        return held
    got = ctypes.create_string_buffer(16)
    # FSOPT_NOFOLLOW | FSOPT_ATTR_CMN_EXTENDED
    if libc.getattrlist(os.fsencode(path), ctypes.byref(PRIVATE), got, 16, ctypes.c_uint32(0x21)):
        return held
    return struct.unpack_from("<q", got.raw, 4)[0]


def main():
    all_of = alone = 0
    for at, _, files in os.walk(sys.argv[1]):
        for name in files:
            path = os.path.join(at, name)
            try:
                held = os.lstat(path).st_blocks * 512
            except FileNotFoundError:
                continue  # of a command at work
            all_of += held
            alone += own(path, held)
    print(-(-all_of // 2**20), -(-alone // 2**20))


main()
