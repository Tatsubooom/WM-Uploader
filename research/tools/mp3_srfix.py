"""実験 T2a: MP3 の fileProps 4バイト目がサンプリング周波数を持つかを確かめる。

仮説: fileProps[3] = (MPEG channel mode << 4) | (MPEG sampling-rate index)
  JSymphonic は常に 0x10 / 0x30 を書く（下位4ビット=0 → 44.1kHz 扱い）。
  48kHz の曲が 44.1kHz で再生され、ピッチと速さが約8%落ちる。

この実験では、04CNTINF.DAT の該当要素と OMA の EA3 ヘッダの、両方の fileProps[3] を書き換える。
  usage: python -I mp3_srfix.py <OMGAUDIO dir> <track id> [--value 0xNN] [--apply]
  --apply なしなら、書き換える内容を表示するだけ（dry-run）。
"""
import os
import struct
import sys

SR = {0: 44100, 1: 48000, 2: 32000}


def main():
    root, tid = sys.argv[1], int(sys.argv[2], 0)
    apply = "--apply" in sys.argv
    forced = None
    if "--value" in sys.argv:
        forced = int(sys.argv[sys.argv.index("--value") + 1], 0)

    oma = os.path.join(root, f"10F{tid >> 8:02X}", f"1{tid:07X}.OMA")
    d = bytearray(open(oma, "rb").read())
    assert d[:3] == b"ea3"
    s = d[6:10]
    tag = ((s[0] & 0x7F) << 21 | (s[1] & 0x7F) << 14 | (s[2] & 0x7F) << 7 | (s[3] & 0x7F)) + 10
    assert d[tag:tag + 3] == b"EA3", hex(tag)
    hdr_len = struct.unpack(">H", d[tag + 4:tag + 6])[0]  # 0x0060
    audio = tag + hdr_len
    fh = d[audio:audio + 4]
    assert fh[0] == 0xFF and fh[1] & 0xE0 == 0xE0, f"no MP3 sync at {audio:#x}: {fh.hex()}"
    sri, ch = (fh[2] >> 2) & 3, (fh[3] >> 6) & 3
    new = forced if forced is not None else (ch << 4) | sri
    p_oma = tag + 0x23

    cnt = os.path.join(root, "04CNTINF.DAT")
    c = bytearray(open(cnt, "rb").read())
    assert c[:4] == b"CNIF"
    cls = struct.unpack(">I", c[0x14:0x18])[0]
    size = struct.unpack(">H", c[cls + 6:cls + 8])[0]
    p_cnt = cls + 0x10 + (tid - 1) * size + 7

    print(f"OMA     {oma}")
    print(f"MP3     sr_idx={sri} ({SR.get(sri)} Hz) chmode={ch}")
    print(f"OMA     @{p_oma:#x}: {d[p_oma]:#04x} -> {new:#04x}")
    print(f"CNTINF  @{p_cnt:#x}: {c[p_cnt]:#04x} -> {new:#04x}")
    if d[p_oma] != c[p_cnt]:
        print("WARN: OMA と CNTINF の値が一致していない")
    if not apply:
        print("(dry-run) 書き換えるには --apply を付ける")
        return
    d[p_oma] = new
    c[p_cnt] = new
    open(oma, "wb").write(d)
    open(cnt, "wb").write(c)
    print("applied")


if __name__ == "__main__":
    main()
