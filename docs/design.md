# WM-Uploader 設計書

対象: NW-S706F（Gen7）。ドライバ不要で、USBマスストレージへのファイル操作だけで動くこと。
フォーマット仕様は [spec/omgaudio-format.md](spec/omgaudio-format.md) にまとめています。

## 1. 機能一覧

| 機能 | 概要 | 依存する未確定事項 |
|---|---|---|
| 転送 | MP3/AAC/WMA は再エンコードせず包むだけ。それ以外は変換してから転送 | T2 |
| 一覧・削除・編集 | 機器のDBを読み、曲・アルバム・アーティストを表示。タグ編集 | — |
| プレイリスト | 01TREE22/03GINF22 | — |
| **ジャケット設定** | 埋め込み画像、フォルダ画像、検索結果、ユーザー指定の画像を機器へ書き込む | T4（方式A/B） |
| **ロスレス対応** | FLAC/ALAC/WAV を受け付け、機器が扱える形式で転送 | T5（LPCM可否） |
| **検索・ダウンロード** | 曲情報とジャケットの検索、yt-dlp による音源の入手 | T6（m4a をそのまま包めるか） |

## 2. 全体構成

```
┌────────────── Wails UI (React/TS) ──────────────┐
│ ライブラリ | 転送キュー | ジャケット | 検索/DL      │
└───────────────────────┬─────────────────────────┘
                        │ app (Wails bindings)  ← CLI(cmd/wmcli) も同じ service 層を使う
┌───────────────────────▼─────────────────────────┐
│ service:  TransferService  LibraryService       │
│           ArtworkService   SearchService        │
└──┬──────────┬───────────┬──────────┬────────────┘
   │          │           │          │
 device/    omg/        media/     providers/
 (検出・     (DB読み書き  (ffprobe・   meta: MusicBrainz, AcoustID
  ロック・    ・OMA包み)   ffmpeg・     art:  CoverArtArchive, 埋め込み, folder.jpg
  バックアップ)            画像処理)    source: LocalFolder, (DL元: 未定)
```

### 2.1 パッケージ構成（Go）

```
cmd/wmcli/            CLI（M1 の検証用。最後まで残す）
internal/device/      ドライブ検出（OMGAUDIO の有無）、排他、バックアップ・復元
internal/omg/         DB モデル
  model.go            Track, Group, Tree, Playlist（機器DBのメモリ上の表現）
  read.go             既存DBの読み込み（JSymphonic・SonicStage どちらが書いたDBも読む）
  write.go            DB 一式の書き出し
  binfmt.go           TableHeader / ClassDesc / Frame の低レベル符号化
internal/oma/         OMA コンテナ
  ea3.go              ea3 タグ（ID3v2.3 系フレーム。TIT2..TXXX..GEOB）
  header.go           EA3 ヘッダ、コーデック別の fileProps
  wrap_mp3.go / wrap_aac.go / wrap_wma.go / wrap_lpcm.go
internal/media/       ffprobe による解析、ffmpeg による変換、MP3 フレーム数え
internal/artwork/     正方形に切り抜き、縮小、ベースラインJPEGで再エンコード
internal/providers/   外部サービス（インターフェースと実装）
internal/service/     ユースケース（UIとCLIから呼ばれる）
internal/store/       PC 側の状態（元ファイル↔機器の曲IDの対応、設定、キャッシュ）
app/ + frontend/      Wails
research/             解析ツールとメモ（展開物は .gitignore で除外）
```

## 3. 基本方針

### 3.1 DB は「読み込み → 全体を作り直す」

SonicStage も JSymphonic も、変更のたびに DB ファイルを全部書き直しています。部分的に更新するより壊れにくいので、同じやり方にします。

1. `device.Lock()`: 二重起動を防ぐ
2. `omg.Read()`: メモリ上のモデルに読み込む
3. モデルを変更する（追加・削除・タグ編集・ジャケット）
4. OMA ファイルを先に書く。新しい曲ID のファイルだけで、既存は触らない
5. DB 一式を `OMGAUDIO\.wmu_tmp\` に書き、読み直して検証する
6. 既存の DB を `.wmu_prev\` に移し、新しい DB を差し替える（Windows では `MoveFileEx` で置き換え）
7. 削除した曲の OMA を消す（最後に行う。途中で抜かれても DB と食い違わない順序）

`OMGAUDIO` 全体のバックアップは、**初回接続時と、DBを書き換える操作の前に毎回** 取ります。保存先は PC 側の `%LOCALAPPDATA%\WM-Uploader\backup\<volume-serial>\<timestamp>\` で、OMA は差分だけコピーします。

### 3.2 曲IDと元ファイルの対応

- 機器の中は曲IDだけで管理されています。元ファイルとの対応は **PC 側の `store`** に持ちます（キー: 機器のボリュームシリアル、元ファイルの音声部分の SHA-1）。
- JSymphonic 独自の `04PATLST.DAT` は読めるようにしますが、自分からは書きません（Sony 純正にないファイルのため）。
- 曲IDは 1〜0xFFFF。空いている一番小さいIDから使います。

### 3.3 文字列

- 各フィールドは UTF-16 で 61 コード単位まで。超えたら切り詰め、サロゲートペアの途中では切らない。
- 実機の JSymphonic 転送で、タイトルが「.」、ファイル名が「..mp3」になっていた。原因は日本語ファイル名の扱いと推定。**タグは ffprobe（UTF-8）で読み、ファイル名はタイトルの代わりにだけ使う**。

## 4. 転送パイプライン

```
入力ファイル
  → media.Probe (ffprobe: codec, bitrate, sr, ch, duration, tags, 埋め込み画像)
  → CodecPolicy.Decide → {Passthrough | Transcode(target)}
  → (Transcode なら ffmpeg で一時ファイルへ)
  → MP3: フレームを走査し、フレーム数・VBRかどうか・正確な長さを得る
  → ArtworkService.Resolve (§5)
  → oma.Wrap(audio, tags, artwork?) → 10Fxx\1yyyyyyy.OMA
  → モデルに Track を追加
（全曲が終わったら）→ omg.Write（§3.1）
```

### 4.1 CodecPolicy

| 入力 | 条件 | 処理 |
|---|---|---|
| MP3 | 32〜320kbps, MPEG1/2 L3 | **44.1kHz なら** そのまま包む。**44.1kHz 以外（48kHz など）は 44.1kHz に変換する**（実機で確認済み。仕様書 §4.2） |
| AAC-LC (.m4a/.mp4) | ≤320kbps、DRM なし | ADTS/raw を包む（T6 で確認） |
| WMA | ≤192kbps、DRM なし | そのまま包む |
| HE-AAC, Opus, Vorbis, ATRAC など | — | 非可逆の目標形式へ変換 |
| **FLAC/ALAC/WAV/AIFF** | ロスレス | `LosslessMode` に従う（§4.2） |

非可逆の目標形式は設定で選べるようにします（既定は AAC-LC 256kbps、選択肢は AAC 320 / MP3 320 V0 など）。非可逆から非可逆への再変換は、劣化するので UI で警告します。

### 4.2 ロスレス対応（`LosslessMode`）

| モード | 内容 | 使える条件 |
|---|---|---|
| `lpcm` | ffmpeg で s16le（必要なら 44.1kHz/16bit に変換）→ OMA(codec 0x04) | **T5 が成功したら既定にする** |
| `aac320` | AAC-LC 320kbps | 常に使える（T5 が失敗したときの既定） |
| `mp3_320` | LAME 320kbps CBR | 常に使える |

- ATRAC Advanced Lossless は対象外です。Sony 独自のエンコーダーが必要で、自前では書けません（仕様書 §6）。
- LPCM はファイルが大きいので、転送前に機器の空き容量と照らし合わせ、UI に予想サイズを出します。
- 24bit やハイレゾの入力は、機器が受け付ける形式に合わせて落とします。

## 5. ジャケット設定

### 5.1 画像の出どころ（優先順。UIでアルバムごとに上書きできる）

1. ユーザーが指定した画像（ドラッグ&ドロップ、ファイル選択）
2. 音源に埋め込まれた画像（ID3 APIC、MP4 covr、FLAC PICTURE）
3. 同じフォルダの `cover.jpg` / `folder.jpg` / `front.*`
4. Cover Art Archive（MusicBrainz のリリースIDから取得）
5. なし

### 5.2 加工

正方形に中央クロップ → `DeviceProfile.ArtworkSize` に縮小 → **ベースラインJPEG**（プログレッシブ不可、品質85、EXIF削除）に再エンコード。

### 5.3 書き込み方式は差し替えられるようにする

```go
type ArtworkWriter interface {
    // 曲単位: OMA の ea3 タグに埋め込む（方式A: GEOB "OMG_FTHBL"）
    EmbedTrack(tag *oma.EA3Tag, jpeg []byte) error
    // アルバム単位: 20Pxx\*.JPG を置き、03GINF01 の PICP/PIC0 を埋める（方式B）
    AttachGroup(m *omg.Model, albumID int, jpeg []byte) error
}
```

T4 の結果を見て、`DeviceProfile` で A、B、両方のどれを使うかを決めます。すでに転送した曲のジャケットを変えるときは、方式A なら ea3 タグ部分だけを書き直します（音声部分には触らない）。

## 6. 検索・ダウンロード

### 6.1 メタデータとジャケットの検索（入手元が決まっていなくても作れる）

| 処理 | 実装 |
|---|---|
| 文字列で検索 | MusicBrainz `/ws/2/recording?query=`（1秒に1リクエストまで。User-Agent は汎用のアプリ名にする） |
| 音で特定 | AcoustID（`fpcalc` で指紋を取る）。タグが壊れた yt-dlp 由来のファイルに効く |
| ジャケット | Cover Art Archive `/release/{mbid}/front-500` |
| キャッシュ | `store` にレスポンスとジャケットを保存 |

UI の流れ: 曲を選ぶ → 候補一覧（タイトル、アーティスト、アルバム、年、ジャケットの小さな画像）→ 決定 → タグとジャケットに反映（PC 側だけでも、機器に書き戻しても可）。

### 6.2 音源の入手元: yt-dlp（決定）

入手元はインターフェースで差し替えられるようにします。最初の実装は `YtDlpProvider` と `LocalFolderProvider` です。

```go
type SourceProvider interface {
    Name() string
    Search(ctx context.Context, q Query) ([]SourceItem, error)
    Fetch(ctx context.Context, item SourceItem, dstDir string, progress func(Progress)) (localPath string, err error)
}
```

#### YtDlpProvider

- **yt-dlp はアプリに同梱しません。** すでに入っている `yt-dlp.exe` を PATH か設定から探して使います（現在 2026.10.26、winget で導入済み）。仕様変更が多いソフトなので、更新はユーザー側（`yt-dlp -U` または winget）に任せます。バージョンは UI に表示します。
- **検索:** `yt-dlp --flat-playlist -J "ytsearch20:<クエリ>"` を実行し、JSON からタイトル、チャンネル、長さ、サムネイルURLを取り出して一覧にします。
- **取得:**
  ```
  yt-dlp -f "bestaudio[ext=m4a]/bestaudio" --no-playlist
         -o "<cache>/%(id)s.%(ext)s" --write-info-json
         --write-thumbnail --convert-thumbnails jpg
         --newline --progress-template "download:%(progress._percent_str)s"
  ```
  - YouTube の m4a（itag 140）は通常 44.1kHz、opus は 48kHz。サンプリング周波数は ffprobe で必ず確かめる。
  - **m4a（AAC-LC、約128kbps）を優先する理由:** 機器が対応している AAC なので、**再エンコードせず OMA に包めます**（T6 次第）。劣化しません。
  - opus しか取れない場合は、AAC 256kbps に変換します（非可逆から非可逆への変換になるので、UI に表示）。
  - `--audio-format mp3` などで yt-dlp 側に変換させることはしません。変換はアプリの CodecPolicy（§4.1）にまとめます。
- **タグ:** `info.json` の `track`、`artist`、`album`、`release_year` を優先します（YouTube Music の自動生成チャンネルなら入っています）。なければ `title` を「アーティスト - 曲名」の形で分解します。そのあと必ず §6.1（MusicBrainz、AcoustID）の照合を通し、ユーザーが候補を確認してから確定します。
  - 既存の `Music\yt-dlp` フォルダの曲がタイトル「.」で転送された件も、この照合で防ぎます。
- **ジャケット:** Cover Art Archive で見つかればそれを使います。なければ YouTube のサムネイル（16:9）を正方形に中央クロップして使います（§5）。
- **ファイル名:** 動画IDだけを使います（`%(id)s`）。日本語や記号によるファイル名の問題を避けるためです。表示名はタグから作ります。
- **既存のフォルダ:** `C:\Users\<user>\Music\yt-dlp` を `LocalFolderProvider` の既定の監視先にします。
- ダウンロードしたものの扱い（権利、利用規約）は利用者の責任とし、アプリは個人の所有曲・視聴範囲での利用を前提とします。

#### 対応サイト（2026-11-17 実装）

| サイト | 検索 | URL | 備考 |
|---|---|---|---|
| YouTube | `ytsearchN:` | 動画・プレイリスト | m4a（AAC 44.1kHz）は再エンコードなし |
| ニコニコ動画 | 公式スナップショット検索API v2（`_context=WM-Uploader`） | 動画・マイリスト・シリーズ | yt-dlp の `nicosearch` は 0 件。音声は AAC 48kHz なので転送時に AAC 320k / 44.1kHz へ変換 |
| X | 不可 | ポスト | 音声だけのストリームがないため `-f .../best -x --audio-format best` で取り出す。1 ポストに複数動画があると全部落ちるので、検索結果では 1 行にまとめる。ログインが要るポストは `--cookies-from-browser` |

#### yt-dlp を同梱しない理由（調査結果）

- **ライセンス:** ソースは Unlicense（パブリックドメイン）。ただし配布されている Windows の exe は PyInstaller で Python とライブラリを同梱しており、GPLv3+ のコードを含むため、exe 全体は GPLv3+ になる（yt-dlp README の Release Files）。同梱するなら GPLv3+ の義務（ソースの提供、ライセンス文の添付）が生じる。pip の wheel は Unlicense のみ。
- **法的リスク:** YouTube の署名（rolling cipher）を解く処理が「技術的保護手段の回避」に当たるとして、ドイツのハンブルク地裁は 2023 年に youtube-dl のサイトをホストしていた Uberspace の責任を認め、2024 年に控訴棄却で確定した。米国では 2020 年に RIAA が DMCA 1201 条で GitHub から削除させたが、後に復活している。日本の著作権法 120条の2 と不正競争防止法も、回避を主な機能とするプログラムの公衆への譲渡を規制している。
- **結論:** このアプリは yt-dlp を同梱・再頒布せず、利用者が自分で入れたものを PATH から呼ぶ（現状どおり）。アプリ自体を公開する場合も、yt-dlp 本体は含めない。

## 7. DeviceProfile

```go
type DeviceProfile struct {
    Model            string // "NW-S706F"
    Generation       int    // 7
    Trees            []TreeDef // 01,02,03,04,22,2D
    MaxTextUnits     int    // 61
    ArtworkMode      ArtworkMode // A | B | Both | None   ← T4 で決める
    ArtworkSize      int         // ← T4 で決める
    SupportsLPCM     bool        // ← T5 で決める
    SupportedCodecs  []Codec
}
```

機種判定は、まず `OMGAUDIO` と `00GTRLST` の内容から世代を推定し、ユーザーに確認してもらいます。SCSI のベンダーコマンドによる自動判定は、SonicStage と同じ方式ですが今回は扱いません。

## 8. テスト

- `omg`: 実機バックアップ（JSymphonic が書いたもの）を **読み込んで書き直し、バイト単位で一致すること**（往復テスト）。テスト用データは個人情報と音声を除いて合成する。
- `oma`: 包んだファイルを ffprobe（FFmpeg の oma デマルチプレクサ）で読み、長さとコーデックが一致すること。
- 実機テストのチェックリスト T1〜T7 は仕様書 §7 にある。

## 9. マイルストーン（改訂版）

0. ~~**M0** 実験 T2a~~ 済: MP3 は 44.1kHz のみ
1. ~~**M1**~~ 済: Go CLI（backup / ls / add / rm）。T2, T3 合格
2. ~~**M2**~~ 済: ジャケット。方式A 単独は不可。拡張レイアウト + OMA の `OMG_FENCA1` + ツリー36 の PICP/PIC0 で表示（T4）
3. ~~**M3**~~ 済: ロスレス。LPCM は再生不可（T5）→ AAC 320k（または MP3 320k）に変換。AAC は ADTS で包む（T6、音も確認済み）
4. **M4** プレイリスト（2026-11-18 実装、実機確認待ち: T8）、タグ編集（済）、まとめての操作（済）
5. ~~**M5**~~ 済: Wails UI（ライブラリ、転送キュー、ジャケット編集、プレイリスト）
6. ~~**M6**~~ 済: 検索。yt-dlp、MusicBrainz・CAA による曲情報とジャケット（2026-11-18）。AcoustID（音声の指紋）は未着手

## 10. ライセンス

- JSymphonic（GPL）のコードは移植しません。挙動とファイル形式を参考にして、自分で実装します。
- SonicStage のバイナリはファイル形式を理解するためだけに解析しました。リポジトリには入れず、配布もしません。
