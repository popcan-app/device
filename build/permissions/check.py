"""Fails when a privileged app's allowlist differs from what its manifest asks.

Usage: check.py <permissions of framework-res as aapt2 xmltree> <allowlist.xml> <package> <aapt2 dump permissions> [<package> <...>]...
"""
import re
import sys
import xml.etree.ElementTree as ET

PRIVILEGED = 0x10


def levels(text):
    out = {}
    for block in re.split(r"\n\s*E: ", text):
        if not block.startswith("permission "):
            continue
        name = re.search(r':name\([^)]*\)="([^"]+)"', block)
        level = re.search(r":protectionLevel\([^)]*\)=(?:\(type 0x11\))?(0x[0-9a-f]+|\d+)", block)
        if name:
            out[name[1]] = int(level[1], 0) if level else 0
    return out


def main(args):
    with open(args[0]) as f:
        known = levels(f.read())
    privileged = {n for n, v in known.items() if v & PRIVILEGED}
    if len(privileged) < 200:
        sys.exit(f"only {len(privileged)} privileged permissions in the framework's manifest")
    allowed = {}
    for e in ET.parse(args[1]).getroot().iter("privapp-permissions"):
        allowed[e.get("package")] = {p.get("name") for p in e.iter("permission")}
    bad = False
    for pkg, dump in zip(args[2::2], args[3::2]):
        with open(dump) as f:
            asked = set(re.findall(r"^uses-permission: name='([^']+)'", f.read(), re.M))
        want = asked & privileged
        have = allowed.pop(pkg, set())
        for n in sorted(want - have):
            print(f"{pkg}: {n} is not in {args[1]}", file=sys.stderr)
            bad = True
        for n in sorted(have - want):
            print(f"{pkg}: {n} in {args[1]} is not a privileged permission it asks for", file=sys.stderr)
            bad = True
    for pkg in allowed:
        print(f"{args[1]} lists {pkg}", file=sys.stderr)
        bad = True
    sys.exit(1 if bad else 0)


main(sys.argv[1:])
