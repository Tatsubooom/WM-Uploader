# research/

解析用のツールとメモです。解析対象そのもの（SonicStage の ISO、展開したバイナリ、JSymphonic）は `.gitignore` で除外しています。

## 展開をやり直す手順
1. ISO をマウントし、中身を `research/extracted/iso/` にコピーする
2. `expand.exe -F:* extracted\iso\Common\OpenMG\Data1.cab extracted\openmg`
3. `python -I tools/isunpack.py extracted/iso/SonicStage/ss/English extracted/ss`（addon、Msc も同様）
4. `git clone --depth 1 https://github.com/brianpipa/jsymphonic jsymphonic-src`

## ツール
- `tools/isunpack.py`: InstallShield（ISc( v6+）CAB の展開。形式の知識は unshield を参考にした自前実装
- `tools/strscan.py`: ASCII / UTF-16LE の文字列を正規表現で探す
- `tools/xref.py`: x86 PE で文字列を参照しているコードを探し、逆アセンブルする（pefile、capstone が必要）

結果は [../docs/spec/omgaudio-format.md](../docs/spec/omgaudio-format.md) にまとめています。
