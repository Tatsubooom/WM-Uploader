# NW-S706F 転送ソフト（SonicStage代替）

## 目的
Sony Walkman NW-S706F（2006〜2007年頃のATRAC世代）に、SonicStageを使わず曲を転送するWindows向けデスクトップアプリを作る。
SonicStage 4.3 ULTIMATEをWindows 11に入れたところ、古いカーネルドライバが原因で起動不能（0xc0000001）になった。そのため **ドライバ不要・USBマスストレージ経由のみ** で動かすことが絶対条件。

## 判明していること
- Walkmanは USBマスストレージ として認識される。曲は `OMGAUDIO` フォルダ内のDB＋OMAファイルで管理する。
- エクスプローラーで直接コピーした音声ファイルは再生されない（公式マニュアルに明記）。必ずDBへの登録が必要。
- 対応形式: MP3 (32–320kbps VBR), WMA (32–192kbps), AAC (16–320kbps), ATRAC / ATRAC Advanced Lossless。
- 参照実装は JSymphonic（GPL, Java）。 https://github.com/brianpipa/jsymphonic
  - NW-S70x は **Generation 7**（profiles dialog の定義: NW-E01x, NW-S60x, NW-S70x, NW-S61x, NW-S71x, NW-A80x）。
  - Gen7: プレイリスト対応・intelligent features対応・ジャケット対応、**鍵ファイル（DvID.DAT）不要**、MP3は非暗号化。
  - DB書き込み: `device/sony/nw/DataBaseOmgaudio.java`, `toolBox/DataBaseOmgaudioToolBox.java`
  - OMAコンテナ化: `title/Oma.java`（ea3タグ）
  - **ジャケット書き込みは未実装**（`DataBaseOmgaudio.writeCovers()` が `// TODO`）。`Oma.java` のコメントにより、ea3タグ内の GEOB フレームでジャケットを保持する形式の可能性あり。SonicStageで転送したジャケット付きOMAファイルを実機から取り出して解析する必要がある。
- ライセンス: ファイル形式を理解して自前で書き直すのは可。コードを直接移植する場合はGPLを継承する。

## 技術構成案
- Go ＋ Wails（UIはReact/TypeScript）。exe 1つで配布する。
- FFmpeg で MP3/AAC 320kbps に変換する。
- 曲情報とジャケットの検索は MusicBrainz API ＋ Cover Art Archive。
- 「ダウンロード」機能の入手元は yt-dlp（ユーザーが導入済みのものを呼び出す。同梱はしない）。

## マイルストーン
1. Go CLI: MP3を1曲 OMGAUDIO に書き込み、実機で再生できることを確認する ← 最優先
2. 曲の一覧表示・削除・プレイリスト
3. ジャケット書き込みの解析と実装
4. Wails UI、メタデータ・ジャケット検索

## 解析結果（2026-11-16）
- 仕様: `docs/spec/omgaudio-format.md`、設計: `docs/design.md`、解析ツール: `research/`
- 実機の初回バックアップ: `backup/walkman_20261116_204839/`（git対象外）。JSymphonicで1曲転送済みの状態。
- SonicStageのDB書き込み本体は `AuraPACAPI.dll`（`CkoDeviceFormatFrank`）。
- ジャケットの候補は2つ。A: OMAのea3にGEOB `OMG_FTHBL`（image/jpeg）を埋め込む。B: `OMGAUDIO\20Pxx\*.JPG` を置き、03GINF01の `PICP`/`PIC0` から参照する。どちらが使えるかは実機テストで決める。
- ロスレス: ATRAC Advanced Losslessは自前では書けない。**リニアPCM（codec 4）は実機で再生不可（3通りのヘッダで確認、2026-11-17）。** ロスレス音源は AAC 320kbps に変換する（T6 で再生と音を確認、2026-11-21。`-mp3` で MP3 320）。
- DBの文字列は1フィールド61 UTF-16コード単位まで。
- **MP3は44.1kHzだけが正しく再生される（実機で確認済み）。** 48kHzは遅く低く鳴り、fileProps[3]を書き換えても直らない。44.1kHz以外は必ず変換してから転送する。
- 実機の現在の状態: 曲ID 1 は44.1kHz/CBR256に差し替えた検証用のOMA。元の状態は `backup/walkman_20261116_212053/` にある。

## 実装状況
- `cmd/wmcli`: devices / ls / add / rm / set / art / pl / rebuild / backup / backups / restore / search / fetch。`go build -o build/bin/wmcli.exe ./cmd/wmcli`
- `internal/omg`: DB の読み書き（JSymphonic が書いた実機 DB と、決定的に作れる 11 ファイルはバイト単位で一致）
- `internal/oma`: ea3 タグ・EA3 ヘッダ・MP3 解析。`internal/media`: ffprobe/ffmpeg。`internal/device`: 検出・バックアップ・復元。`internal/core`: 転送・削除
- バックアップは `%LOCALAPPDATA%\WM-Uploader\backup\<ボリュームシリアル>\`（OMA はプールして重複コピーしない）
- 既存 DB の `00GTRLST` SYSB の値は引き継ぐ（JSymphonic の符号バグで 0xD1010100 になっている。新規は 0xD0000000）

- GUI: `gui/`（Wails v2 + React/TS）。`cd gui && wails build` で `gui/build/bin/WM-Uploader.exe` ができる。ドラッグ＆ドロップで転送、ジャケットを自動で探す、曲ごとにタグを編集できる。
  - **Walkman への書き込みは「Walkman に転送」ボタンのときだけ（2026-11-22）。** 本体の曲の削除・移動・アルバム編集・ジャケット・プレイリストは `gui/session.go` のセッション（`core.Library.Stage()`）でメモリ上のモデルだけを変え、転送時に バックアップ → `ApplyStaged`（OMA は 1 曲 1 回だけ書き換え）→ キューの曲を追加 → `Commit` → 削除した曲の OMA を消す、の順でまとめて書く。削除した曲 ID は `DB.Reserved` で同じ転送の新しい曲に再利用させない。未反映の変更は左ペインの「未反映の変更」で一覧・取り消しでき、閉じるときは確認する。
  - **GUI はアルバムを見せず、曲とプレイリストで管理する（2026-11-22）。** 本体の再生画面はアルバムの画像を出す（曲に埋め込んだ画像ではない）ので、曲ごとにジャケットを付けるため **1 曲 = 1 アルバム**（アルバム名 = 曲名、重複は " (2)"。`core.SongAlbum`）で転送し、まとまりはプレイリストで作る。左ペイン（`WalkmanPane.tsx`）はプレイリスト（旧アルバムと同じ操作: 並べ替え・名前・削除・ドラッグで追加/移動）と「プレイリストに入っていない曲」。曲の編集は `SongEditor.tsx`（`core.EditSong`）。右の転送キューは追加先（新しいプレイリスト / 既存のプレイリスト / 入れない）ごとのグループ（`QGroup`）で、曲ごとにアーティストとジャケット。既存のアルバム（SonicStage や旧版で転送したもの）は「曲ごとに分ける」（`core.SplitAlbums`）で同名のプレイリストにする。プレイリストは `omg.Playlist.UID`（アプリ内だけの ID）で指す。
  - ジャケットの調整（`CoverEditor.tsx`、`CropCover`）: 拡大と位置を選んで正方形に切り出す。yt-dlp のサムネイルは正方形にする前の元画像を `<id>.orig.jpg` に残し、そこから切り出す。
- 検索・ダウンロード: `internal/source`（yt-dlp を PATH から呼ぶ。同梱しない）。CLI の保存先は `%USERPROFILE%\Music\WM-Uploader`（`<動画ID>.m4a` / `.jpg` / `.info.json`）。**GUI のダウンロードは一時ファイル（2026-12-03）**: `%LOCALAPPDATA%\WM-Uploader\downloads\<PID>\<n>\` に 1 件ずつ置き、その曲がすべて転送されたかキューから外されたとき・取り消し/失敗のとき・アプリ終了時に消す（`gui/tempfiles.go`）。異常終了の残りは次の起動時に消す。取り消しは `taskkill /T` でプロセスツリーごと止める（yt-dlp.exe は PyInstaller で子プロセスが本体のため、親だけ殺すとダウンロードが最後まで続き、次の取得が待たされていた）。チャプター分割は曲ごとのチャプターに見えるときだけ（`Info.SongChapters`: 6 分以上・平均 60 秒以上・30 秒未満が 1/4 以下。歌詞の行ごとのチャプターで 1 行 1 曲になっていた）。**自分のリスト（2026-12-26）**: 検索タブの「ログインする」で **Firefox のログイン**（`YtDlp.Login` → `--cookies-from-browser firefox`）を使い、「自分のリスト」に YouTube（高く評価した動画 LL・後で見る WL・各再生リスト）/ ニコニコ（いいね・あとで見る・各マイリスト）を一覧する（`source.MyLists`、開くと `source.Library` で 100 件ずつ）。YouTube は yt-dlp `--flat-playlist -I`、ニコニコは nvapi `v1/users/me/...`（`X-Frontend-Id: 6`）。ニコニコの Cookie は yt-dlp `--cookies` で一時ファイルに書き出して nicovideo.jp の分だけメモリに持ち、ファイルはすぐ消す。**Firefox 専用**: Chrome 系の Cookie は Windows では yt-dlp で読めない（起動中はロック、Chrome 127 以降は App-Bound Encryption。2026-12-26 に Chrome で確認）。ニコニコのいいねは `v1/users/me/likes`（`/likes/items` はいいねを付ける API で 400）、マイリストは `v2/mylists/<id>`（yt-dlp と同じ。2026-12-26 に実アカウントで確認）。CLI は `-login`。`wmcli search [-site nico]` / `wmcli fetch [-add] [-login]`、GUI は右ペインの「検索・ダウンロード」タブ。対応: YouTube（検索・URL）、ニコニコ動画（検索は公式のスナップショット検索API v2。yt-dlp の nicosearch は 0 件しか返さない）、X（URL のみ。`-x` で動画から音声だけ取り出す。1 ポスト複数動画はまとめて取得）。取得した曲は転送キューに入る（m4a は再エンコードなし、サムネイルがジャケット）。アーティスト名には投稿者名（YouTube はチャンネル名、「- Topic」は外す。ニコニコは投稿者、X はアカウントの表示名。`Info.UploaderName`）を自動で入れる。幅 12 を超えるときもそのまま入れ、キューで赤く表示して直してもらう。
- 曲情報の検索: `internal/meta`（MusicBrainz の release 検索・取得、Cover Art Archive。1 秒 1 回に制限し、503 は再試行。User-Agent に個人情報は入れない）。GUI は転送キューのアルバムの「曲情報を検索」で、アルバム名・曲名・曲順・ジャンル・ジャケットを反映する。アーティスト名は幅12以内のときだけ候補にする（Various Artists は使わない）。実サーバーでの確認は `go test -tags live ./internal/meta`。
- 世代対応（2026-11-18）: `core.Identify` が 保存済みの選択 > USB VID/PID（`internal/device/models.go`、networkwm-js の devices.ts などの事実データ）> DvID.DAT（第3世代=非対応）> 拡張形式 DB（第7世代）の順で判定。`core.ProfileFor(gen)`: 第7世代=拡張レイアウト・ジャケット・AAC・アーティスト幅12、第4〜6世代=基本レイアウト（JSymphonic と同じ）・ジャケットなし・MP3 のみ（AAC も MP3 320 に変換）・幅制限なし（61 文字）。判定できないと `ErrUnknownGeneration`（GUI は世代選択、CLI は `wmcli gen N`。`%LOCALAPPDATA%\WM-Uploader\devices.json` にボリュームシリアルごとに保存）。第4〜6世代は実機未確認。NW-S706F の PID は **054C:02E3**（実機で確認、2026-11-20。INQUIRY は "SONY WALKMAN"）。
- プレイリスト: `internal/omg/playlist.go`（ツリー 22）、`wmcli pl`、GUI 左ペインの「プレイリスト」タブ。グループの形式は SonicStage の DLL で確認済み、**実機で確認済み（T8、2026-11-20）: 00GTRLST でツリー 22 を levels=1 と宣言しないと、本体がグループと曲をばらばらに読んで壊れる（SonicStage の空 DB は 0）。** 空のプレイリストは本体に表示されない（害はなく、DB には残る。曲を足すと表示される。2026-11-21 に確認）。
- 上限（T7）: グループ 2040・1893 曲の DB を実機ですぐ読めた（2026-11-21）。
- 2026-11-17: 実機の曲をすべて削除した（空の拡張形式 DB）。`20P` に使われていない JPG が 8 枚残っている（Apex One 対策で消していない）。

## 注意
- **GUI に説明文を入れない（2026-12-26、ユーザーの指示）。** 画面の文言は「曲をドロップ」「曲を探す」のような短い語句だけにし、操作の説明・仕組みの説明・長いツールチップは書かない。
- **yt-dlp は同梱・再頒布しない。** 本体のソースは Unlicense だが、Windows 版 exe（PyInstaller）は GPLv3+ のコードを含み、全体として GPLv3+ になる。加えて、YouTube の保護を回避するツールの頒布は、日本では著作権法 120条の2 や不正競争防止法に触れるおそれがある（ドイツでは youtube-dl のホスティング事業者が敗訴、2024年に確定）。ユーザーが自分で入れた yt-dlp を呼ぶ形を続ける。
- 実機（Walkman）を書き換える前に、`OMGAUDIO` フォルダ全体をバックアップすること。
- アーティスト名は幅12まで（全角6 / 半角12。実機の再生画面で実測）。`wmcli add -artist` で指定し、省略すると `Unknown`。ファイルのタグにあるアーティスト名は使わない。
- **ジャケット表示に成功（2026-11-17）。** 必要だったのは SonicStage 形式の拡張レイアウト（21ツリー、ツリー36、`A_WM`、マウントログ `AFMNTLOG.DAT`）。JSymphonic 形式だと本体が Simple Mode になり、ジャケットが出ない。画像は OMA の GEOB `OMG_FENCA1`（200px）と `20Pxx\JMiiii{P0,01,02}.JPG`（200/96/32）を ツリー36 の PICP/PIC0 から参照する。
- Trend Micro Apex One が、`wmcli.exe` による JPG の連続削除を検知してプロセスを止め、exe を隔離した。画像ファイルは消さずに新しい名前で書くこと。
