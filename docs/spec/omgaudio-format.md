# OMGAUDIO フォーマット仕様（NW-S706F / Generation 7）

調査日: 2026-11-16
対象機: NW-S706F（4GB、USBマスストレージ）

## 情報源と確度ラベル

| ラベル | 意味 |
|---|---|
| **[実機]** | 実機 `D:\OMGAUDIO` のバイト列で確認済み（JSymphonic 0.3.0 が書いた状態） |
| **[Sony]** | SonicStage 4.3 ULTIMATE（OpenMG 5.0.00.200711280 ビルド）のバイナリ解析で確認 |
| **[JS]** | JSymphonic のソース（GPL）の記述。実機で裏付けがないもの |
| **[仮説]** | 状況証拠のみ。実機テストで確かめる必要がある |

解析で主に見たバイナリ（`research/extracted/` 以下。gitには入れていない）:

- `openmg/AuraPACAPI.dll`: Walkman DB の書き込み本体。クラス名 `CkoDeviceFormatFrank`、`CFrankProtocolWrapper`、`CAadTransfer_*`
- `openmg/EA3FringeLib.dll`, `openmg/OmgEA3Frng.dll`: ea3 タグ（OMA メタデータ）の読み書き
- `openmg/Frank.dll`, `openmg/Aura.dll`: デバイスプロパティ（COM）

---

## 1. 全体構成 [実機][Sony]

```
X:\OMGAUDIO\
  00GTRLST.DAT          ツリー定義（どのキーでどのツリーを組むか）
  01TREE01..04,22,2D.DAT ツリー（グループ→曲IDの並び）
  02TREINF.DAT          ツリーごとの総再生時間など
  03GINF01..04,22,2D.DAT グループ情報（アルバム名・アーティスト名など）
  04CNTINF.DAT          曲情報（曲IDごとに1件）
  05CIDLST.DAT          コンテンツID（DRM用。MP3なら全部ゼロ）
  10Fxx\1yyyyyyy.OMA    音声本体（xx = 曲ID/256 の16進2桁、yyyyyyy = 曲IDの16進7桁）
  04PATLST.DAT          ※JSymphonic独自（元ファイルのパス）。Sony純正にはない
  db_backup\            ※JSymphonic独自
X:\NWWM\                (機器側の管理ファイル。触らない)
```

Sony のコードが参照する、そのほかのファイル [Sony]。いずれもこの機種での必須性は未確認です。

- `05CHINDC.DAT`, `07GTCHLG.DAT`, `08EDTERN.DAT`, `SRCIDLST.DAT`, `ACTIVITY.DAT`
- `MACLIST%01X.DAT`: ATRAC DRM の U-MAC。MP3 には不要
- `A_WM\EXGINF%02X.DAT`, `A_WM\EXTREE%02X.DAT`, `A_WM\EXCNTINF.DAT`, `A_WM\ARTSTINF.DAT`, `A_WM\ARTISTLK.DAT`: Artist Link などの拡張機能用
- `CONNECT\*`

**方針:** 最初は JSymphonic と同じファイル構成（上の表）だけを書きます。拡張ファイルは、実機の挙動を見て必要になったときに足します。

### 1.1 OMA ファイル名 [Sony][実機]

Sony 側の書式文字列は `%c:\OMGAUDIO\10F%02X\1000%04X.OMA` です。曲IDは16ビットです。

- フォルダ = `10F` + `(id >> 8)` を16進2桁
- ファイル = `1` + `id` を16進7桁 + `.OMA`
- 例: id=1 → `10F00\10000001.OMA`

---

## 2. DB ファイル共通構造 [実機][JS]

数値はすべて **ビッグエンディアン**、文字列は **UTF-16BE**（BOMなし）です。

```
+0x00  TableHeader (16B)
         magic[4]  例 "GTLT" "TREE" "GPIF" "GTIF" "CNIF" "CIDL"
         01 01 00 00
         u8  classCount (1 or 2)
         00 x7
+0x10  ClassDescription × classCount (16B each)
         magic[4]  例 "SYSB" "GTLB" "GPLB" "TPLB" "GPFB" "GTFB" "CNFB" "CILB"
         u32 offset   クラス本体の開始位置（ファイル先頭から）
         u32 length   クラス本体の長さ（ClassHeaderを含む）
         00 x4
+off   ClassHeader (16B)
         magic[4]
         u16 elementCount
         u16 elementSize
         u32 aux1, u32 aux2   （クラスにより意味が異なる。多くは 0）
       Element × elementCount
       （ゼロ埋めで length まで）
```

### 2.1 タグ付き文字列フィールド（「フレーム」）[実機]

`03GINF` / `04CNTINF` / `02TREINF` のテキスト欄はどれも次の形です。

```
char[4] frameId   例 "TIT2" "TPE1" "TALB" "TCON" "TSOP" "PICP" "PIC0" "XSOT"
u16     encoding  = 0x0002 (UTF-16BE)
u16be[] text      NUL終端なし、残りはゼロ埋め
```

- フレーム長は `0x80` 固定です。ヘッダの6バイトを除くと、テキストに使えるのは **最大 0x7A バイト = 61 UTF-16 コード単位** です。
- JSymphonic には、長い文字列が来るとはみ出す不具合があります。自前実装では **コード単位で61に切り詰め、サロゲートペアの途中で切らない** ようにします。

各要素の先頭16バイトの形 [実機]:

```
u8[8]  前置（CNFB: 00 00 | protect u16 | fileProps u32 。GPFB/GTFB: 全0）
u32    key        再生時間の合計（ミリ秒）。CNFBでは曲の長さ
u16    frameCount 後に続くフレーム数（CNFB=5, GPFB(01)=6, GPFB(2D)=1または2, GTFB=1）
u16    frameSize  = 0x0080
```

---

## 3. 各ファイル

### 3.1 00GTRLST.DAT [実機]

- `GTLT`、2クラス: `SYSB`(0x30, 0x70) と `GTLB`(0xA0, 0xE20)
- `SYSB` ヘッダ: count=1, size=0x50, aux=`D0000000 00000000`
- `GTLB` ヘッダ: count=0x2D, size=0x50, aux=`00000006 04000000`
- GTLB 要素（0x50B）: `u16 treeNo | u16 kind | 00×12 | u16 keyCount | 00 00 | key1[4] | key2[4] | 00×20 | 付加[...]`

| treeNo | kind | keys | 意味 |
|---|---|---|---|
| 0x01 | 1 | (none) | アルバム（01TREE01/03GINF01） |
| 0x02 | 3 | TPE1 | アーティスト |
| 0x03 | 3 | TALB | アルバム |
| 0x04 | 3 | TCON | ジャンル |
| 0x22 | 2 | — | プレイリスト |
| 0x2D | 3 | TPE1, TALB + `TRNOTTCCTTCC` | アーティスト→アルバム（Gen7 の階層表示） |
| その他 5..0x2C | 0 | — | 未使用（空要素として並べる） |

### 3.2 01TREExx.DAT [実機][JS]

- `TREE`、2クラス: `GPLB`(0x30, **0x4010 固定**) と `TPLB`(0x4040, 可変)
- `GPLB` ヘッダ: count=グループ数, size=8, aux1=グループ数
- GPLB 要素（8B）: `u16 groupIdIn03GINF | u16 level(1:グループ / 2:2Dツリーの子 / 0) | u16 firstIndexInTPLB(1始まり) | 00 00`
- `TPLB` ヘッダ: count=曲数, size=2, aux1=曲数
- TPLB 要素: `u16 trackId` をツリーの表示順に並べたもの。16バイト境界までゼロ埋め
- **上限:** GPLB は 0x4000/8 = **2048グループ**まで（1ツリーあたり）

### 3.3 03GINFxx.DAT [実機][Sony]

- `GPIF`、1クラス `GPFB`
- 要素サイズとフレーム構成は Sony のコード（`AuraPACAPI.dll` のツリー定義、0x6d232f10 付近）で確認しました。

| ファイル | 要素サイズ | フレーム |
|---|---|---|
| 03GINF01 | 0x310 | TIT2(アルバム) TPE1 TCON TSOP **PICP PIC0** |
| 03GINF02/03/04 | 0x90 | TIT2 |
| 03GINF22 | 0x310（要素0件） | — |
| 03GINF2D | 0x110 | TIT2, XSOT（アーティスト行・アルバム行が交互。先頭は空要素） |

`PICP` / `PIC0` はジャケット用です（§5）。

### 3.4 02TREINF.DAT [実機]

- `GTIF`、`GTFB`(0x20, 0x1F00)、count=0x2D, size=0x90
- 要素1〜4: key=全曲の合計ミリ秒、TIT2=空
- 要素0x22: key=0
- 要素0x2D: key=合計ミリ秒、TIT2=`"STD_TPE1"`
- それ以外はゼロ

### 3.5 04CNTINF.DAT [実機]

- `CNIF`、`CNFB`、size=0x290、count=**最大の曲ID**（欠番も空要素で埋める）
- 要素:

```
00 00
u16 protect   FFFF=保護なし / FFFE=暗号化MP3 / 0001=ATRAC LSI DRM
u32 fileProps コーデック情報（§4.2）
u32 lengthMs
00 05 00 80   (frameCount=5, frameSize=0x80)
TIT2 TPE1 TALB TCON TSOP  各0x80
```

実機の値: `0000 FFFF 0390DD10 0002D2A8 0005 0080`
→ MP3、VBR、MPEG1 Layer3、256kbps、ステレオ、185,000ms

### 3.6 05CIDLST.DAT [実機]

- `CIDL`、`CILB`、size=0x30、count=最大曲ID
- MP3 の場合は全部ゼロ

### 3.7 プレイリスト（01TREE22 / 03GINF22）[Sony][推定]

- **[Sony]** SonicStage のツリー 0x22 用グループのクラスは、フレームが `TIT2 TPE1 TCON TSOP PICP PIC0`（要素 0x310）。`AuraPACAPI.dll` のコンストラクタ 0x6d24d5fb（vtable 0x6d30f188）で生成し、直後に 0x22 を渡して登録している（呼び出し元 0x6d259b92, 0x6d26dcca）。
- **[推定]** 以下は他のツリーと同じ規則を当てはめたもの。実機ではまだ試していない。
  - 1 プレイリスト = level 1 のグループ 1 つ。表示順に GPLB に並べ、`groupId` は 03GINF22 の位置（1 始まり）
  - 曲は TPLB の連続した範囲（再生順）。空のプレイリストは first=0
  - 03GINF22 の要素: key = 曲の長さの合計（ms）、`TIT2` = プレイリスト名、ほかは空（既存の `PICP`/`PIC0` は引き継ぐ）
  - 02TREINF のツリー 0x22 の key = 曲を持つグループの key の合計。`TIT2` は空のまま
  - 同じ曲を 2 回入れられるかは不明なので、重複は入れない
- 実装: `internal/omg/playlist.go`。既存の DB から読み込み、書き直しても消えないようにした（以前はツリー 22 を毎回空にしていた）。

#### T8 実機テスト（NW-S706F、2026-11-20）
1. 00GTRLST のツリー 22 を **levels=0**（SonicStage のプレイリストなし DB と同じ）のまま、「2 曲」と「空」の 2 つを書いた → プレイリストは 1 つしか出ず、中に正体不明の項目（全部 Unknown、選ぶとファイルエラー）が混ざった。
2. 同じく levels=0 で「2 曲」と「1 曲」にした → 項目が 5 つ（グループ 2 + 曲 3）に増え、ほとんど Unknown。**levels=0 だと、本体はグループと曲をばらばらの項目として読む**。
3. **levels=1**（ブックマークのツリー 10〜15 と同じ）にした → 2 つとも名前つきで表示され、曲の順番も書いたとおり（イワシ → やじゅまん）。正常。
- → プレイリストがあるときは levels=1 を宣言する（`playlistLevels`）。ないときは SonicStage と同じ 0。
- 本体の挙動: プレイリストの最後の曲が終わると、次のプレイリストの先頭へ続けて再生する。
- 同じ曲を複数のプレイリストに入れるのは問題なし（やじゅまんを 2 つに入れた）。
- 空のプレイリスト（first=0、key=0）を levels=1 で書いた → **本体には表示されない**。ほかのプレイリストには影響なし（壊れた項目も出ない）。DB には残るので、曲を足せば表示される（2026-11-21 に実機で確認）。

---

## 4. OMA ファイル [実機][Sony]

```
0x000  "ea3" 03 00  00 00  size(syncsafe 4B)   ← ID3v2.3 と同じ形のヘッダ
0x00A  フレーム列（ID3v2.3 フレーム: id[4] size(u32 BE, 非syncsafe) flags[2] body）
       テキストは encoding=0x02 (UTF-16BE)
...    ゼロ埋め（タグ全体を 0x80 単位などに揃える。実機例は 0xC00 まで）
0xC00  "EA3" 02 00 60 | protect(2B) | 00×24        ← EA3 ヘッダ（0x60 バイト）
0xC20  fileProps(4B) | 形式固有 12B
0xC30  00×48
0xC60  音声データ（MP3 はフレーム列そのもの）
```

実機の値: ea3 サイズ = `00 00 17 76`（syncsafe で 3062）+10 = 0xC00。EA3 の 0xC20 は `0390DD10 0002D2A8 00001E1E 00000000` で、長さ 185,000ms、7710 フレームです。

### 4.1 ea3 フレーム（曲メタデータ）[実機][Sony]

JSymphonic が書くもの: TIT2 TPE1 TALB TCON TXXX(`OMG_TRACK`=トラック番号) TYER TXXX(`OMG_TRLDA`=日付 "yyyy/MM/dd HH:mm:ss") TLEN

Sony が使う TXXX のキー（`AuraPACAPI.dll` の一覧から抜粋）:

- `OMG_TRACK`, `OMG_TRLDA`, `OMG_TPE1S`（読み）, `OMG_TIT2S`, `OMG_ALBMS`, `OMG_ATPE1`（アルバムアーティスト）, `OMG_AGENR`
- ジャケット関連: `OMG_FTHBL`（§5）, `OMG_FATHL`, `OMG_FCRCA`, `OMG_FPRCA`, `OMG_FENCA` など
- DRM 関連（使わない）: `OMG_LSI`, `OMG_ULINF`, `OMG_BKLSI`

### 4.2 fileProps（4B）[実機][JS][Sony]

| byte0 codec | 意味 | byte1..3 |
|---|---|---|
| 0x00 | ATRAC3 | ATRAC のパラメータ |
| 0x01 | ATRAC3plus | 〃 |
| 0x02 | AAC | `u16 (0x5000+kbps)`, `ch<<4 \| srIdx` |
| 0x03 | MP3 | `0x80 CBR / 0x90 VBR`, `mpegVer<<6 \| layer<<4 \| brIdx`, `0x10 stereo / 0x30 mono` |
| 0x04 | LPCM | FFmpeg の oma デマルチプレクサは「44.1kHz/16bit/ステレオ/ビッグエンディアン固定」として扱う。パラメータ欄は未確定（§6） |
| 0x05 | WMA | `u16 (0x4000+kbps)`, `0x44 CBR / 0x45 VBR` |

**MP3 は 44.1kHz のみ [実機で確認]（2026-11-16）:**
- 48kHz の MP3（MPEG1 L3、VBR）を包んで転送したところ、再生はできたが約8%遅く、ピッチも低かった（44.1kHz で再生されている）。
- fileProps[3] の下位4ビットをサンプリング周波数の番号に書き換えても（`0x10→0x11`、`mp3_srfix.py`）**変化しなかった**。この値はサンプリング周波数として使われていない。
- 同じ音源を ffmpeg で **44.1kHz / CBR 256k** に変換して差し替えたところ、**正しい速さで再生された**。
- → **MP3 は必ず 44.1kHz で転送する。** 44.1kHz 以外の MP3 は 44.1kHz に変換してから包む。AAC や LPCM でも同じ制約があるかは、それぞれのテスト（T5, T6）で 48kHz も試して確かめる。

AAC の srIdx の対応: 96k=0, 88.2k=1, 64k=2, 48k=3, 44.1k=4, 32k=5, 24k=6, 22.05k=7, 16k=8, 12k=9, 11.025k=0xA, 8k=0xB

MP3 の EA3 固有部分: `u32 lengthMs | u32 frameCount | 00×4`
AAC の EA3 固有部分: `u32 lengthMs | u32 ? | 00×4`（JSymphonic の近似式は怪しい。**[仮説]**）

---

## 5. ジャケット [Sony][仮説]

SonicStage のバイナリから、**2種類の仕組み** が見つかりました。この機種がどちらを読むかは実機テストで決めます。

### 5.1 方式A: OMA に埋め込むサムネイル（GEOB `OMG_FTHBL`）

- `EA3FringeLib.dll` は ea3 フレームを列挙し、GEOB フレームの説明文字列の先頭8文字が `OMG_FTHB` と一致するかを調べています（0x6070256a 付近）[Sony]。
- `OmgEA3Frng.dll` と `Frank.dll` では、MIME `image/jpeg` をプロパティ ID 0x2201 として GEOB に設定しています [Sony]。
- GEOB 本体の並びは ID3v2.3 と同じです。DRM 用 GEOB（`binary`/`OMG_LSI`）を JSymphonic が読むときのオフセットとも一致します [JS]。

```
GEOB frame body:
  u8   encoding = 0x02
  char mime[] = "image/jpeg\0"
  u16be filename[] = (空) 00 00
  u16be desc[] = "OMG_FTHBL" 00 00
  u8   data[] = JPEG
```

- **未確定:** 画像のサイズ（実機の画面は推定 128×128 程度）、プログレッシブJPEGが使えるか、ファイルサイズの上限

### 5.2 方式B: グループ画像ファイル + 03GINF01 の PICP/PIC0

- `CkoDeviceFormatFrank::SetGroupPicturesToGroup` / `GetGroupPicturesFromGroupFringe` は、アルバムのグループ（03GINF01）に画像を関連付けます [Sony]。
- 画像ファイルの置き場所は `\OMGAUDIO\20Pcc\` です。名前のテンプレートは `20Pcc\1Gssssxx.JPG`（AuraPACAPI 0x6d2b4c20）[Sony]。
  - `cc`: id & 0x1F を `%02X`
  - `1G`: 別のパラメータを `'G'+n` で文字にしたもの
  - `ssss`: id を `%04X`
  - `xx`: 連番（`%d%d`）または `P0`
- 同じ関数が `%03d%03d`（幅・高さ。1000以上なら `000000`）と `;` をつないで値を作っています。PICP/PIC0 の中身は `"WWWHHH;<パス>"` のような形と推定します [仮説]。
- フォルダを探すワイルドカード `20P??` がありました [Sony]。周辺コードに `CreateGroupTreesForAura1` があるため、写真や動画を扱える上位機種（Aura 系）専用の可能性があります [仮説]。

### 5.3 検証手順

1. 方式A: 1曲に GEOB `OMG_FTHBL`（JPEG を 128×128、160×160、240×240 で試す）を埋め込んで転送し、再生画面に表示されるかを見る。
2. 表示されなければ方式B: `20P00\...JPG` を置き、PICP/PIC0 を埋めて試す。
3. どちらも駄目な場合: 仮想マシン（Windows XP）で SonicStage を動かし、ジャケット付きで転送した OMA と DB を取り出して比べる。ホストのドライバ問題は仮想マシンなら起きない。USB パススルーが必要。

---

## 6. ロスレス [Sony][仮説]

SonicStage が持っている変換処理（`AuraPACAPI.dll` の `CAadTransfer_*`）:

- `Mp3_to_OmbMp3`, `Mp4Aac_to_OmbAac`, `Wma_to_OmbWma`: 包むだけ（再エンコードしない）
- **`WavPcm_to_OmbPcm`**: WAV のリニアPCMを OMA に包む。ATRAC エンコーダーは使わない
- `OmaAAL_to_OmaAt3x`, `OmbAAL_to_OmbAt3x`: 機器が AAL に非対応なら、ATRAC Advanced Lossless を ATRAC3/3plus に落とす
- 機器が対応しているかどうかは、実行時に SCSI のベンダーコマンドで問い合わせている（`CFrankProtocolWrapper`、`GetDeviceCommonCapability`、`bSupport_AACLC` など）

ここから言えること:

1. **ATRAC Advanced Lossless を自前で書くのは無理**です。エンコーダーは Sony 独自のもので、FFmpeg もデコードしかできません。
2. **LPCM を OMA に包む方式（codec 0x04）** が使えれば、FLAC/ALAC/WAV → PCM → OMA で本当のロスレス転送ができます。ATRAC エンコーダーは不要です。
   - 未確定: S706F が LPCM OMA を再生できるか。EA3 ヘッダの LPCM 用フィールド。
   - 容量の目安: 44.1kHz/16bit のステレオで約 10MB/分。4GB に約6時間分。
3. 2が駄目な場合は、ロスレス音源を **AAC 320kbps または MP3 320kbps** に変換します。機器の上限は AAC が 320、MP3 が 320、WMA が 192 です。

---

## 7. 実機で確認する項目（優先順）

| # | 項目 | 方法 |
|---|---|---|
| T1 | JSymphonic で転送済みの曲が再生できるか | **済: 再生できたが、テンポとピッチが低い**（48kHz の MP3） |
| T2a | 48kHz の MP3 の扱い | **済: fileProps の書き換えでは直らず、44.1kHz に変換したら正常。MP3 は 44.1kHz のみ** |
| T2 | 自前で書いた DB で MP3 が再生できるか（M1） | Go CLI で書いて実機で確認 |
| T3 | 日本語タグ、61文字ちょうど、サロゲートペア | 〃 |
| T4 | GEOB `OMG_FTHBL` のジャケットが表示されるか | §5.3 |
| T5 | LPCM OMA（codec 4）が再生できるか | 16bit/44.1k の1曲を転送 |
| T6 | AAC（.m4a を包んだもの）の再生と表示時間 | **合格**（ADTS で包む。変換した AAC 320 の音も正常、2026-11-21） |
| T7 | 曲数が多いとき（>2048グループ、>4096曲）の挙動 | 生成したダミーデータで。**合格**（2040 グループ・1893 曲を実機ですぐ読めた、2026-11-21） |
| T8 | プレイリスト（§3.7）が本体に表示され、順番どおりに再生されるか | **合格（levels=1 にして解決、2026-11-20）**。空のプレイリストは本体に表示されない（害はない） |

---

## 8. 実機テストの記録（2026-11-17）

### T2/T3（合格）
- 自前の DB 生成と OMA（MP3 44.1kHz、VBR はそのまま包む、AAC と opus は変換）で、4曲とも正しい速さで再生された。日本語の表示も問題なし。
- FFmpeg の oma デマルチプレクサは、VBR の MP3 の長さを誤って推定する（JSymphonic のファイルでも同じ）。実機の表示は DB の値どおりで正しい。

### アーティスト名の表示幅（実測）
- 再生画面のアーティスト行は **全角6文字 / 半角12文字** まで。スクロールしない（スクロールするのはタイトル行だけ）。
- → アプリでは「幅12（全角=2, 半角=1, East Asian Ambiguous=2）」を上限とし、超える名前は受け付けない。

### T4 方式A（GEOB `OMG_FTHBL`）: **表示されず**
- 128/160/240/500px のベースライン JPEG を、`02 | "image/jpeg\0" | "" | "OMG_FTHBL" | JPEG` の形で埋め込んだが、どれも表示されなかった。

### T4 方式B の詳細（AuraPACAPI の逆アセンブル、0x6d23974f / 0x6d2b4c20）
- 関数 `(groupItem, pictures[≤5])` は、各画像について次の処理をする。
  1. 元画像の幅と高さを取得する（どちらも999以下でなければエラー）
  2. パスを作る: `\OMGAUDIO\20Pcc\1GssssXX.JPG`
     - `cc` = groupId(property 0x50018, ≤0xFFFF) & 0x1F を `%02X`
     - `ssss` = groupId を `%04X`
     - `1G` = デバイス側の値が1以下ならそのまま。それ以外は `'G'+(v>>4)`, `'G'+(v&15)`
     - `XX` = 1枚目は `P0`、2枚目以降は `%d%d`
  3. `\OMGAUDIO\20Pcc` を作り、元の JPEG を **加工せずにコピー**する
  4. グループのプロパティに `"%03d%03d;20Pcc\1GssssXX.JPG"`（幅・高さ・相対パス）を設定する
- PIC0 と PICP のどちらに書くかは未確定。実験で決める（PIC0 のみ / PICP のみ / 両方）。

### T4 方式B（初回）: 表示されず
- `PIC0` だけ、`PICP` だけ、両方（値は `"WWWHHH;20Pcc\1GssssP0.JPG"` 1つ）の3パターンとも表示されなかった。

### 正しい形式（georgewoodall82/jsymphonic PR #2。NW-A808 の実機で表示を確認済み）
- **OMA:** GEOB の MIME は `image/jpeg`、説明は **`OMG_FENCA1`**、中身は **200×200 のベースライン JPEG**。説明 `OMG_FTHBL` は別用途。
- **アルバムのサムネイル:** 1アルバムにつき3枚（200/96/32px）
  - `PICP = "200200;20Pxx\??iiiiP0.JPG"`
  - `PIC0 = "096096;20Pxx\??iiii01.JPG|032032;20Pxx\??iiii02.JPG"`
  - `??` はツリー番号を文字にしたもの（A80x の tree 36 なら `JM`。tree 01 なら SonicStage のパス生成は `1G` のまま）。
- 参考: lvmxn/walkman-research（MIT）の日本向け S 系のダンプでは、`PICP`/`PIC0` は空だった。
- 実験（2026-11-17）: 曲1と2は OMA の `OMG_FENCA1` だけ、曲3と4は `OMG_FENCA1` と `20P` の3サイズ・`PICP`/`PIC0`。

## 9. 拡張レイアウト（SonicStage 形式）— 2026-11-17 実装

- 現象: JSymphonic 形式（6ツリー、`A_WM` なし）だと、NW-S706F は **「Simple Mode」** で起動し、ジャケット欄には本体標準の画像（青地に白の WM マーク）が出る。
- 原因（NW-A808 の解析と同じ）: 本体は `A_WM/AFMNTLOG.DAT` に記録された `01TREE01.DAT` と `04CNTINF.DAT` の更新時刻を、実際のファイルと比べている。食い違うか、ログがなければ Simple Mode になる。
- 実装（`internal/omg/extended.go`, `mountlog.go`）
  - `00GTRLST`: 0x36 要素、21 ツリー（01-04, 10-15, 22, 2D, 2E, 2F, 30-36）、GTLB ヘッダ `21, 0x04070000`、SYSB `D0000000`
  - `02TREINF`: ツリー名（`AR_BOKMK1_PL` … `STD_TPE1_THUMBNAIL`）とキー
  - ツリー 2F（評価）、30（ジャンル→アーティスト→アルバム）、31（年→アーティスト）、32-34（頭文字。74 グループを固定）、35（最近の転送）、**36（アーティスト→アルバム、`PICP`/`PIC0` 付き）**
  - 本体が書くツリー（10-15, 2D, 2E, 35）は、既存の内容が存在する曲だけを参照していれば引き継ぐ
  - `A_WM/EXCNTINF.DAT`（ARCI/ARCB 0x30）、`A_WM/EXCNTMTA.DAT`（EXCM/EXCB 0x2A0。TSOT/TSOA/TYER/TRCK/PCNT）
  - コンテンツID（24 バイト、SonicStage と同じ形）を OMA EA3 ヘッダ +8、`05CIDLST`、`A_WM` の3か所でそろえる
  - 最後に `01TREE01` と `04CNTINF`（および 07GTCHLG の対象ツリー）の mtime を2秒単位に丸めて設定し、読み戻した時刻を BCD で `AFMNTLOG`（DTBL、MLBL 1/3/4）と `07GTCHLG` に書く
- 検証用: `research/tools/omgcheck.py <OMGAUDIO>`

### 結果（2026-11-17）: **ジャケット表示に成功**
- 拡張レイアウト + マウントログで Simple Mode が解消し、再生画面とアルバム一覧にジャケットが表示された。
- 表示を確認した構成: OMA の GEOB `OMG_FENCA1`（200×200 ベースライン JPEG）+ ツリー36 のアルバムに `PICP=200200;20Pxx\JMiiiiP0.JPG`、`PIC0=096096;…01.JPG|032032;…02.JPG`（ファイルは3枚とも存在）。
- どちらか一方だけで足りるかは未検証（曲3・4は OMA 側だけの状態で、表示されるかは未確認）。
- **再生画面はアルバムの画像（ツリー36 の PICP/PIC0）を使う（2026-11-22）。** 同じアルバムの 1 曲だけ OMA の `OMG_FENCA1` を別の画像（カラーバー）にしても、再生画面・アルバム一覧とも元のアルバムの画像のままだった。→ 曲ごとに別のジャケットを出すには、曲ごとに別のアルバムにするしかない。
- 注意: Trend Micro Apex One の挙動監視が、`wmcli.exe` による JPG の連続削除で、プロセスの強制終了と実行ファイルの隔離を行った。→ 画像は上書き・削除せず、新しい名前で書く方針にする。

### T5 リニア PCM（2026-11-17）: **再生不可**
- 44.1kHz/16bit/ステレオの PCM を codec 0x04 で包み、3通り（props `04000000` BE、`04002400` BE、`04000000` LE）を試した。3つとも本体が「再生不可」と表示した。
- NW-S706F の公式対応形式にも LPCM はない。→ **この機種でロスレスにできるのは ATRAC Advanced Lossless だけで、自前では作れない。** FLAC/WAV などは非可逆（AAC 320kbps。T6 で確認済み。`-mp3` で MP3 320kbps）に変換する。
- 実験用のコード（`AddOptions.Lossless`, `wmcli add -lossless`）は残してあるが、使わない。

### T6 AAC（2026-11-17）: **ADTS ストリームなら再生できる**
- 4通りを試した。V1（ADTS、コピー）と V4（ADTS、AAC 320k に再エンコード）は再生できた。V2（MP4 の `mdat` の中身）と V3（MP4 丸ごと）は、再生すると曲の終わりまで飛び、しばらく固まった。
- 形式: codec `02`、props `02 | u16(0x5000+kbps) | ch<<4 | srIdx`、EA3 固有部分 `u32 lengthMs | u32 ADTS フレーム数 | 0`、payload = ADTS。
- 方針: AAC-LC 44.1kHz（YouTube の m4a など）は再エンコードせずに ADTS に包み直す。それ以外（opus、FLAC/WAV、44.1kHz 以外）は AAC-LC 320kbps / 44.1kHz に変換する（`wmcli add -mp3` で MP3 320 も選べる）。
- 音の確認（2026-11-21）: Opus 48kHz を AAC-LC 320kbps / 44.1kHz に変換したもの（3:03）が、正しい速さと音程で最後まで再生できた。
- 48kHz の AAC は MP3 と同じく念のため変換する（48kHz の AAC をそのまま包むのは試していない）。

### T7 PC 側（2026-11-18、`internal/omg/limits_test.go`）
- 8000 曲 / 1000 アルバム / 300 アーティストの DB は問題なく作れる（約 2 秒）。曲数の上限は ID の 65535。
- 先にあふれるのはグループ数。1 ツリー 2048 グループまでで、いちばん厳しいのはツリー 33（頭文字 74 + アーティスト + アルバム）。目安は **アルバム数 + アーティスト数 ≦ 1974**。
- 転送の前に、仮の DB を作ってこの上限を確かめる（`core.CheckFits`）。超えるときは何もコピーせずにエラーにする。

### T7 実機（2026-11-21）: **合格**
- 1 曲ずつのアルバム 1890 個・アーティスト 70 人を足し、全部で 1893 曲・アルバム 1893・アーティスト 73 にした。ツリー 33 のグループは 74 + 73 + 1893 = 2040（上限 2048 の手前）。
- NW-S706F はすぐに読み込み、エラーは出なかった。アルバム・アーティストの一覧を最後まで開けた。既存の曲・プレイリスト・追加した曲も再生できた。
- 1 曲ずつ追加・削除しても、どちらも失敗はなかった（追加 1890 曲は数分）。
