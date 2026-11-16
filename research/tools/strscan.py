"""Scan binaries for ASCII / UTF-16LE strings matching a regex.

usage: python -I strscan.py <regex> <file-or-dir>... [--min N] [--files]
"""
import os
import re
import sys

args = [a for a in sys.argv[1:] if not a.startswith("--")]
minlen = 4
for a in sys.argv:
    if a.startswith("--min="):
        minlen = int(a[6:])
only_files = "--files" in sys.argv
pat = re.compile(args[0])
asc = re.compile(rb"[\x20-\x7e]{%d,}" % minlen)
wide = re.compile(rb"(?:[\x20-\x7e]\x00){%d,}" % minlen)


def walk(paths):
    for p in paths:
        if os.path.isdir(p):
            for r, _, fs in os.walk(p):
                for f in fs:
                    yield os.path.join(r, f)
        else:
            yield p


for path in walk(args[1:]):
    try:
        b = open(path, "rb").read()
    except OSError:
        continue
    hits = []
    for m in asc.finditer(b):
        s = m.group().decode()
        if pat.search(s):
            hits.append((m.start(), "a", s))
    for m in wide.finditer(b):
        s = m.group().decode("utf-16le")
        if pat.search(s):
            hits.append((m.start(), "w", s))
    if not hits:
        continue
    if only_files:
        print(len(hits), path)
        continue
    for off, k, s in sorted(hits):
        print(f"{path}:{off:#x}:{k}: {s}")
