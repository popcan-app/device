"""Guards what a stream's server can end Android's media server with: patch.py <libmediaplayerservice.so> <out>.

ARTPConnection divides the bits received by whole seconds, which are 0 within the first one. On x86_64 that
ends the process; arm64 divides by zero to 0.

MyHandler::parsePlayResponse aborts on an entry of RTP-Info that names no track or lacks its url, seq or
rtptime. The start of each abort becomes a jump to the next entry.
"""

import struct
import sys

SECONDS = bytes.fromhex(
    "4889ca"  # mov rdx, rcx
    "48c1ea3f"  # shr rdx, 63
    "48c1e912"  # shr rcx, 18
    "01d1"  # add ecx, edx
)
AT_LEAST_ONE = bytes.fromhex(
    "48c1e912"  # shr rcx, 18
    "83f901"  # cmp ecx, 1
    "83d100"  # adc ecx, 0
    "0f1f00"  # nop
)
BITS = bytes.fromhex("c1e0038d900000008089cef7d609d60f84")
DIVIDE = bytes.fromhex("99f7f9")
SITES = 3
X86_64, AARCH64 = 62, 183

ENTRY = bytes.fromhex("4c89a528ffffff")  # mov [rbp-0xd8], r12
THIS = bytes.fromhex("488b9d20ffffff")  # mov rbx, [rbp-0xe0]
NEXT = {
    X86_64: (0x10B23D, bytes.fromhex("4c8d3d54eb04004c8ba528ffffff")),
    AARCH64: (0x108CAC, bytes.fromhex("e10740f9b51240f9")),
}
ABORTS = {
    X86_64: (
        (0x10B660, bytes.fromhex("488d3d5ae1f2ff488d35f915"), ENTRY),  # no url
        (0x10B6EC, bytes.fromhex("660f57c0660f298540ffffff"), THIS),  # no track
        (0x10B683, bytes.fromhex("488d3dcef2f3ff488d35d615"), THIS),  # no seq
        (0x10B6A6, bytes.fromhex("488d3d4378f3ff488d35b315"), THIS),  # no rtptime
    ),
    AARCH64: (
        (0x109080, bytes.fromhex("60f9fff000e42091"), b""),
        (0x109110, bytes.fromhex("c1f9ffd0213c2291"), b""),
        (0x1090A4, bytes.fromhex("00faff90008c2791"), b""),
        (0x1090C8, bytes.fromhex("c0f9ff9000ec3d91"), b""),
    ),
}


def sites(lib):
    found, at = [], lib.find(SECONDS + BITS)
    while at >= 0:
        end = at + len(SECONDS + BITS) + 4
        if DIVIDE in lib[end : end + 6]:
            found.append(at)
        at = lib.find(SECONDS + BITS, at + 1)
    return found


def jump(machine, at, to):
    if machine == X86_64:
        return b"\xe9" + struct.pack("<i", to - at - 5)
    return struct.pack("<I", 0x14000000 | (to - at >> 2) & 0x3FFFFFF)


def skip_entries(lib, machine):
    to, code = NEXT[machine]
    for at, before, _ in ((to, code, b""),) + ABORTS[machine]:
        if lib[at : at + len(before)] != before:
            raise ValueError(f"other code at {at:#x}")
    for at, _, restore in ABORTS[machine]:
        new = restore + jump(machine, at + len(restore), to)
        lib[at : at + len(new)] = new


def patch(lib):
    machine = int.from_bytes(lib[18:20], "little")
    if lib[:4] != b"\x7fELF" or machine not in (X86_64, AARCH64):
        raise ValueError("not a library of x86_64 or arm64")
    out = bytearray(lib)
    if machine == X86_64:
        at = sites(lib)
        if len(at) != SITES:
            raise ValueError(f"{len(at)} divisions instead of {SITES}")
        for a in at:
            out[a : a + len(SECONDS)] = AT_LEAST_ONE
    skip_entries(out, machine)
    return bytes(out)


if __name__ == "__main__":
    with open(sys.argv[1], "rb") as f:
        patched = patch(f.read())
    with open(sys.argv[2], "wb") as f:
        f.write(patched)
