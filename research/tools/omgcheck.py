"""Consistency check of an extended OMGAUDIO database (what the player verifies at start-up).

usage: python -I omgcheck.py <OMGAUDIO dir>
Checks: mount log times == file mtimes (Simple Mode), content IDs agree in OMA / 05CIDLST / A_WM,
the 21 declared trees exist, and tree 36 picture paths point to existing files.
"""
import datetime
import os
import struct
import sys


def find(d, name):
    for e in os.listdir(d):
        if e.lower() == name.lower():
            return os.path.join(d, e)
    return os.path.join(d, name)


def bcd(t):
    t = datetime.datetime.fromtimestamp(t)
    v = [t.year // 100, t.year % 100, t.month, t.day, t.hour, t.minute, t.second]
    return bytes(((n // 10) << 4) | (n % 10) for n in v) + b"\0"


def classes(b):
    n = b[8]
    out = []
    for i in range(n):
        d = b[0x10 + 0x10 * i:]
        off = struct.unpack(">I", d[4:8])[0]
        cnt, size = struct.unpack(">HH", b[off + 4:off + 8])
        out.append((b[off:off + 4].decode(), [b[off + 0x10 + j * size: off + 0x10 + (j + 1) * size] for j in range(cnt)]))
    return out


def main(d):
    ok = True

    def bad(msg):
        nonlocal ok
        ok = False
        print("NG ", msg)

    log = open(find(find(d, "A_WM"), "AFMNTLOG.DAT"), "rb").read()
    t1 = bcd(os.path.getmtime(find(d, "01TREE01.DAT")))
    t2 = bcd(os.path.getmtime(find(d, "04CNTINF.DAT")))
    print("mount log  DTBL", log[0x40:0x48].hex(), log[0x48:0x50].hex(), "files", t1.hex(), t2.hex())
    if log[0x40:0x48] != t1 or log[0x48:0x50] != t2:
        bad("mount log times differ from file times -> Simple Mode")
    m1 = log[0xD0:0xE0]
    if m1[0] != 1 or m1[8:16] != t1:
        bad(f"MLBL 1 = {m1.hex()}")

    gt = dict(classes(open(find(d, "00GTRLST.DAT"), "rb").read()))
    trees = [struct.unpack(">H", e[:2])[0] for e in gt["GTLB"] if struct.unpack(">H", e[2:4])[0]]
    print("declared trees:", " ".join(f"{t:02X}" for t in trees))
    for t in trees:
        for f in (f"01TREE{t:02X}.DAT", f"03GINF{t:02X}.DAT"):
            if not os.path.exists(find(d, f)):
                bad(f"missing {f}")

    cid = [e[:24] for e in classes(open(find(d, "05CIDLST.DAT"), "rb").read())[0][1]]
    info = [e[:24] for e in classes(open(find(find(d, "A_WM"), "EXCNTINF.DAT"), "rb").read())[0][1]]
    meta = [e[:24] for e in classes(open(find(find(d, "A_WM"), "EXCNTMTA.DAT"), "rb").read())[0][1]]
    cnt = classes(open(find(d, "04CNTINF.DAT"), "rb").read())[0][1]
    for i, e in enumerate(cnt, 1):
        if e[4:8] == b"\0\0\0\0":
            continue
        p = os.path.join(d, f"10F{i >> 8:02X}", f"1{i:07X}.OMA")
        h = open(p, "rb").read(0x80000)
        s = h[6:10]
        tag = 10 + ((s[0] << 21) | (s[1] << 14) | (s[2] << 7) | s[3])
        oc = h[tag + 8: tag + 32]
        same = oc == cid[i - 1] == info[i - 1] == meta[i - 1]
        cover = "OMG_FENCA1".encode("utf-16-be") in h[:tag]
        print(f"#{i}: cid {oc.hex()} {'OK' if same and any(oc) else 'MISMATCH'}  cover={'yes' if cover else 'no'}")
        if not same or not any(oc):
            bad(f"content ID of #{i}")

    g36 = classes(open(find(d, "03GINF36.DAT"), "rb").read())[0][1]
    for e in g36:
        frames = [e[16 + k * 0x80:16 + (k + 1) * 0x80] for k in range(struct.unpack(">H", e[12:14])[0])]
        tags = {f[:4].decode(): f[6:].decode("utf-16-be").rstrip("\0") for f in frames}
        for v in (tags.get("PICP", "") + "|" + tags.get("PIC0", "")).split("|"):
            if ";" in v:
                rel = v.split(";", 1)[1].replace("\\", os.sep)
                exists = os.path.exists(os.path.join(d, rel))
                print(f"  36 {tags['TIT2']!r}: {v} {'OK' if exists else 'MISSING'}")
                if not exists:
                    bad(f"missing picture {rel}")
    print("RESULT:", "OK" if ok else "NG")


if __name__ == "__main__":
    main(sys.argv[1])
