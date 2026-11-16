"""x86 PE helper: find code that references a file offset / VA and disassemble around it.

usage:
  python xref.py <pe> refs <file_off_hex>[,<file_off_hex>...] [--before N] [--after N]
  python xref.py <pe> dis <va_hex> <count>
  python xref.py <pe> str <va_hex>            # print string (ascii or utf16) at VA
Requires: pefile, capstone.
"""
import re
import struct
import sys

import capstone
import pefile

pe = pefile.PE(sys.argv[1], fast_load=True)
base = pe.OPTIONAL_HEADER.ImageBase
data = pe.__data__
md = capstone.Cs(capstone.CS_ARCH_X86, capstone.CS_MODE_32)
md.skipdata = True


def off2va(o):
    return base + pe.get_rva_from_offset(o)


def va2off(va):
    return pe.get_offset_from_rva(va - base)


def text_sections():
    for s in pe.sections:
        if s.Characteristics & 0x20000000:  # executable
            yield s


def strat(va):
    o = va2off(va)
    b = data[o:o + 256]
    if len(b) > 1 and b[1] == 0:
        s = b.decode("utf-16le", "replace").split("\0")[0]
        return "L" + repr(s)
    return repr(b.split(b"\0")[0].decode("latin1"))


def annotate(ins):
    extra = ""
    for m in re.finditer(r"0x([0-9a-f]{6,8})", ins.op_str):
        v = int(m.group(1), 16)
        try:
            o = va2off(v)
        except Exception:  # noqa: BLE001
            continue
        if 0 < o < len(data):
            s = strat(v)
            if len(s) > 4 and all(31 < ord(c) < 127 or c in "'L" for c in s[:12]):
                extra += f"   ; {s[:80]}"
    return extra


def dis(va, count):
    o = va2off(va)
    for i, ins in enumerate(md.disasm(data[o:o + count * 8], va)):
        if i >= count:
            break
        print(f"{ins.address:08x}: {ins.mnemonic:6} {ins.op_str}{annotate(ins)}")


def refs(targets, before, after):
    pats = {t: struct.pack("<I", t) for t in targets}
    for s in text_sections():
        start, end = s.PointerToRawData, s.PointerToRawData + s.SizeOfRawData
        blob = data[start:end]
        for t, p in pats.items():
            for m in re.finditer(re.escape(p), blob):
                site = off2va(start + m.start())
                print(f"\n==== ref to {t:#x} {strat(t)} near {site:#x}")
                dis(site - before * 4, before + after)


def calls(target, before, after):
    """find E8 rel32 calls to target VA"""
    for s in text_sections():
        start = s.PointerToRawData
        blob = data[start:start + s.SizeOfRawData]
        for i in range(len(blob) - 5):
            if blob[i] != 0xE8:
                continue
            site = off2va(start + i)
            rel = struct.unpack_from("<i", blob, i + 1)[0]
            if (site + 5 + rel) & 0xFFFFFFFF == target:
                print(f"\n==== call {target:#x} at {site:#x}")
                dis(site - before * 4, before + after)


cmd = sys.argv[2]
opt = {a.split("=")[0]: int(a.split("=")[1]) for a in sys.argv[3:] if a.startswith("--")}
if cmd == "refs":
    tg = [off2va(int(x, 16)) for x in sys.argv[3].split(",")]
    refs(tg, opt.get("--before", 30), opt.get("--after", 60))
elif cmd == "calls":
    calls(int(sys.argv[3], 16), opt.get("--before", 30), opt.get("--after", 10))
elif cmd == "dis":
    dis(int(sys.argv[3], 16), int(sys.argv[4]))
elif cmd == "str":
    print(strat(int(sys.argv[3], 16)))
