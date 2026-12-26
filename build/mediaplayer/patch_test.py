import ctypes
import mmap
import os
import platform
import signal
import sys
import unittest

from patch import AARCH64, AT_LEAST_ONE, BITS, DIVIDE, SECONDS, SITES, X86_64, patch

SITE = SECONDS + BITS + bytes(4) + DIVIDE


def library(machine, n):
    return b"\x7fELF" + bytes(14) + machine.to_bytes(2, "little") + b"\x90".join([SITE] * n)


def bitrate(code, received, seconds):
    r, w = os.pipe()
    pid = os.fork()
    if pid == 0:
        page = mmap.mmap(-1, mmap.PAGESIZE, prot=mmap.PROT_READ | mmap.PROT_WRITE | mmap.PROT_EXEC)
        page.write(bytes.fromhex("89f84889f1") + code + b"\xc3")  # mov eax, edi; mov rcx, rsi; code; ret
        call = ctypes.CFUNCTYPE(ctypes.c_int, ctypes.c_int, ctypes.c_long)(ctypes.addressof(ctypes.c_char.from_buffer(page)))
        os.write(w, str(call(received, int(seconds * (1 << 18)))).encode())
        os._exit(0)
    os.close(w)
    _, status = os.waitpid(pid, 0)
    with os.fdopen(r) as f:
        return -os.WTERMSIG(status) if os.WIFSIGNALED(status) else int(f.read())


class Patch(unittest.TestCase):
    def test_every_division_is_guarded(self):
        before = library(X86_64, SITES)
        after = patch(before)
        self.assertEqual(len(after), len(before))
        self.assertEqual(after.count(AT_LEAST_ONE + BITS), SITES)
        self.assertNotIn(SECONDS, after)

    def test_another_library_is_refused(self):
        for lib in (library(X86_64, SITES - 1), library(X86_64, SITES + 1), patch(library(X86_64, SITES)), library(3, SITES), b"#!/bin/sh"):
            with self.assertRaises(ValueError):
                patch(lib)

    def test_arm64_stays_as_it_is(self):
        self.assertIsNone(patch(library(AARCH64, 0)))

    @unittest.skipUnless(sys.platform == "linux" and platform.machine() == "x86_64", "runs x86_64 code")
    def test_rate(self):
        guarded = patch(library(X86_64, SITES))[20 : 20 + len(SITE)]
        self.assertEqual(bitrate(SITE, 5000, 0.5), -signal.SIGFPE)
        self.assertEqual(bitrate(guarded, 5000, 0), 40000)
        self.assertEqual(bitrate(guarded, 5000, 0.5), 40000)
        for seconds in (1, 1.9, 2, 7, 3600):
            self.assertEqual(bitrate(guarded, 5000, seconds), bitrate(SITE, 5000, seconds))


if __name__ == "__main__":
    unittest.main()
