"""Minimal InstallShield (ISc( v6+) cabinet extractor — research use only.

Format knowledge follows the public unshield project. Supports split files across
volumes, raw-deflate block compression, and the simple obfuscation scheme.

usage: python -I isunpack.py <dir containing data1.hdr> <out dir> [--list]
"""
import os
import struct
import sys
import zlib

MAX_FILE_GROUP_COUNT = 71
FLAG_SPLIT, FLAG_OBFUSCATED, FLAG_COMPRESSED, FLAG_INVALID = 1, 2, 4, 8


def u16(b, o): return struct.unpack_from("<H", b, o)[0]
def u32(b, o): return struct.unpack_from("<I", b, o)[0]
def u64(b, o): return struct.unpack_from("<Q", b, o)[0]


def cstr(b, o):
    e = b.index(b"\0", o)
    return b[o:e].decode("cp1252", "replace")


def deobfuscate(data: bytearray, seed: int = 0) -> bytearray:
    for i in range(len(data)):
        x = data[i] ^ 0xD5
        x = ((x >> 2) | (x << 6)) & 0xFF
        data[i] = (x - ((seed + i) % 0x47)) & 0xFF
    return data


def inflate_blocks(raw: bytes, expanded: int) -> bytes:
    out = bytearray()
    p = 0
    while p < len(raw) and len(out) < expanded:
        n = u16(raw, p); p += 2
        chunk = raw[p:p + n]; p += n
        d = zlib.decompressobj(-15)
        out += d.decompress(chunk + b"\x03\x00")
    return bytes(out)


class Cab:
    def __init__(self, d):
        self.d = d
        self.hdr = open(os.path.join(d, "data1.hdr"), "rb").read()
        h = self.hdr
        assert h[:4] == b"ISc(", "not an InstallShield cab"
        self.cd = u32(h, 12)
        cd = self.cd
        self.ft_off = u32(h, cd + 0x0C)
        self.dir_count = u32(h, cd + 0x1C)
        self.file_count = u32(h, cd + 0x28)
        self.ft_off2 = u32(h, cd + 0x2C)
        self.ft = cd + self.ft_off
        self.vols = {}

    def vol(self, n):
        if n not in self.vols:
            self.vols[n] = open(os.path.join(self.d, f"data{n}.cab"), "rb").read()
        return self.vols[n]

    def dirname(self, i):
        return cstr(self.hdr, self.ft + u32(self.hdr, self.ft + i * 4))

    def files(self):
        h = self.hdr
        for i in range(self.file_count):
            o = self.ft + self.ft_off2 + i * 0x57
            fd = dict(
                index=i,
                flags=u16(h, o),
                expanded=u64(h, o + 0x02),
                compressed=u64(h, o + 0x0A),
                data_offset=u64(h, o + 0x12),
                name=cstr(h, self.ft + u32(h, o + 0x3A)),
                dir=u16(h, o + 0x3E),
                volume=u16(h, o + 0x55),
            )
            if fd["flags"] & FLAG_INVALID or not fd["name"]:
                continue
            fd["dirname"] = self.dirname(fd["dir"]) if fd["dir"] < self.dir_count else ""
            yield fd

    def vol_header(self, n):
        v = self.vol(n)
        o = 20
        return dict(first_index=u32(v, o + 8), last_index=u32(v, o + 12),
                    first_offset=u64(v, o + 16), first_comp=u64(v, o + 32),
                    last_offset=u64(v, o + 40), last_comp=u64(v, o + 56))

    def read(self, fd):
        n = fd["volume"]
        need = fd["compressed"] if fd["flags"] & FLAG_COMPRESSED else fd["expanded"]
        raw = bytearray()
        vh = self.vol_header(n)
        if fd["index"] == vh["last_index"] and vh["last_comp"] != need:
            off, take = vh["last_offset"], vh["last_comp"]
        else:
            off, take = fd["data_offset"], need
        raw += self.vol(n)[off:off + take]
        while len(raw) < need:
            n += 1
            vh = self.vol_header(n)
            take = min(vh["first_comp"], need - len(raw))
            raw += self.vol(n)[vh["first_offset"]:vh["first_offset"] + take]
        if fd["flags"] & FLAG_OBFUSCATED:
            deobfuscate(raw)
        if fd["flags"] & FLAG_COMPRESSED:
            return inflate_blocks(bytes(raw), fd["expanded"])
        return bytes(raw)


def main():
    src, out = sys.argv[1], sys.argv[2]
    listing = "--list" in sys.argv
    cab = Cab(src)
    ok = bad = 0
    for fd in cab.files():
        rel = os.path.join(fd["dirname"].replace("\\", os.sep), fd["name"])
        if listing:
            print(f'{fd["expanded"]:>10} v{fd["volume"]} f{fd["flags"]:02x} {rel}')
            continue
        try:
            data = cab.read(fd)
            if len(data) != fd["expanded"]:
                raise ValueError(f"size {len(data)} != {fd['expanded']}")
            p = os.path.join(out, rel)
            os.makedirs(os.path.dirname(p), exist_ok=True)
            if os.path.exists(p):
                p += f".{fd['index']}"
            open(p, "wb").write(data)
            ok += 1
        except Exception as e:  # noqa: BLE001 - research tool, report and continue
            print("FAIL", rel, e)
            bad += 1
    if not listing:
        print(f"extracted {ok}, failed {bad}")


if __name__ == "__main__":
    main()
