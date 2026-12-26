"""Guards the bitrate of an RTP stream in Android's media server: patch.py <libmediaplayerservice.so> <out>.

ARTPConnection divides the bits received by whole seconds, which are 0 within the first one. On x86_64 that
ends the process; arm64 divides by zero to 0, so its library is left alone and nothing is written.
"""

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


def sites(lib):
    found, at = [], lib.find(SECONDS + BITS)
    while at >= 0:
        end = at + len(SECONDS + BITS) + 4
        if DIVIDE in lib[end : end + 6]:
            found.append(at)
        at = lib.find(SECONDS + BITS, at + 1)
    return found


def patch(lib):
    machine = int.from_bytes(lib[18:20], "little")
    if lib[:4] != b"\x7fELF" or machine not in (X86_64, AARCH64):
        raise ValueError("not a library of x86_64 or arm64")
    if machine == AARCH64:
        return None
    at = sites(lib)
    if len(at) != SITES:
        raise ValueError(f"{len(at)} divisions instead of {SITES}")
    out = bytearray(lib)
    for a in at:
        out[a : a + len(SECONDS)] = AT_LEAST_ONE
    return bytes(out)


if __name__ == "__main__":
    with open(sys.argv[1], "rb") as f:
        patched = patch(f.read())
    if patched is not None:
        with open(sys.argv[2], "wb") as f:
            f.write(patched)
