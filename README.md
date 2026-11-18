# WM-Uploader

ソニーのウォークマン NW-S706F（2006〜2007年頃の機種）に、SonicStage を使わずに曲を転送する Windows 用のソフトです。

SonicStage は新しい Windows では動かないことがあります（古いドライバのせいで起動できなくなる例があります）。このソフトはドライバを使わず、USB マスストレージとしてつないだウォークマンの `OMGAUDIO` フォルダに、曲のファイルとデータベースを直接書き込みます。

> **このソフトはソニー株式会社とは関係ありません。** ソニーが作ったものでも、ソニーが認めたものでもありません。「WALKMAN」「ウォークマン」「SonicStage」「ATRAC」はソニーグループの商標または登録商標です。このソフトでは、対応機種を説明するためだけにこれらの名前を使っています。

## できること

- **曲の転送**: ファイルやフォルダ（zip も可）をドラッグ＆ドロップすると、アルバムごとにまとめて転送します
  - MP3（44.1kHz）と AAC（m4a）は再エンコードせずにそのまま転送します
  - それ以外の形式（FLAC、WAV、Opus、44.1kHz 以外の MP3 など）は、FFmpeg で AAC 320kbps（または MP3 320kbps）に変換してから転送します
- **ジャケット**: 埋め込み画像、同じ名前の画像、`cover.jpg` などを自動で使います。画像をアルバムにドロップして差し替えることもできます
- **曲の管理**: 一覧、削除、タグの編集、曲の別アルバムへの移動
- **プレイリスト**: 作成・並べ替え・名前の変更・削除
- **曲情報の検索**: [MusicBrainz](https://musicbrainz.org/) でアルバム名・曲名・曲順・ジャンルを調べ、[Cover Art Archive](https://coverartarchive.org/) からジャケットを取得します
- **動画サイトの検索と音声の取得**（任意）: ユーザーが自分でインストールした [yt-dlp](https://github.com/yt-dlp/yt-dlp) を呼び出します。詳しくは[下記](#yt-dlp-を使う機能について)を読んでください
- **自動バックアップ**: ウォークマンに書き込む前に、毎回 `OMGAUDIO` フォルダをバックアップします

## 対応機種

| 機種 | 状態 |
|---|---|
| NW-S706F | 実機で確認済み |
| 同じ世代の NW-S70x / S60x / S71x / S61x / E01x / A80x | 未確認（データベースの形式は同じとされています） |

- 暗号化を使わない形式（MP3、AAC）だけを扱います。**ATRAC への変換と、暗号化・DRM を扱う機能はありません。** 鍵ファイル（DvID.DAT）を必要とする古い世代の機種には対応していません。
- 実機では、MP3 は 44.1kHz だけが正しい速さで再生されます。それ以外のサンプリング周波数は自動で変換します。
- アーティスト名は、再生画面に収まる幅（全角 6 文字 / 半角 12 文字）までにしています。

## 必要なもの

- Windows 10 / 11
- [FFmpeg](https://ffmpeg.org/)（`ffmpeg` と `ffprobe` に PATH が通っていること）
  ```
  winget install Gyan.FFmpeg
  ```
- yt-dlp（動画サイトの機能を使う場合だけ。同梱していません）
  ```
  winget install yt-dlp.yt-dlp
  ```

## ビルド

Go 1.26 以降、Node.js 20 以降、[Wails v2](https://wails.io/) が必要です。

```
# GUI 版（gui/build/bin/WM-Uploader.exe ができます）
cd gui
wails build

# CLI 版
go build -o build/bin/wmcli.exe ./cmd/wmcli
```

テスト:

```
go test ./...
go test -tags live ./internal/meta   # MusicBrainz の実サーバーに問い合わせるテスト
```

## 使い方

### GUI

1. ウォークマンを USB でつなぎ、`WM-Uploader.exe` を起動します
2. 右の「転送キュー」に曲やフォルダをドロップします
3. アルバム名・アーティスト名・曲順を確認します（「曲情報を検索」で MusicBrainz から埋めることもできます）
4. 「Walkman に転送」を押します
5. 抜くときは、Windows の「ハードウェアの安全な取り外し」を使ってください

### CLI

```
wmcli devices                         接続中のウォークマンを一覧表示
wmcli ls                              曲の一覧
wmcli add [-artist A] FILE...         曲を転送
wmcli rm ID...                        曲を削除
wmcli set [-title T] [-album B] ID    タグを変更
wmcli art ID IMAGE                    ジャケットを設定
wmcli pl ls|new|add|set|rename|mv|del プレイリスト
wmcli backup / backups / restore NAME バックアップと復元
wmcli search / fetch                  動画サイトの検索と取得（yt-dlp が必要）
```

`wmcli help` で全部のオプションを表示します。

## バックアップ

データベースを書き換える前に、`OMGAUDIO` フォルダ全体を次の場所へ自動でバックアップします。

```
%LOCALAPPDATA%\WM-Uploader\backup\<ボリュームシリアル>\
```

同じ曲のファイルは一度しか保存しません。`wmcli restore` で元に戻せます。

このソフトはデータベースの形式を独自に解析して書き込んでいます。万一に備えて、大事な曲は PC 側にも残しておいてください。

## yt-dlp を使う機能について

- yt-dlp は**同梱も再頒布もしていません**。使う場合は、ユーザーが自分でインストールしてください。このソフトは PATH にある yt-dlp を呼び出すだけです。
- 取得してよいのは、権利者が許可しているもの、または法律で認められた範囲のものだけです。各サイトの利用規約と、お住まいの国の法律に従ってください。日本では、違法にアップロードされたものと知りながらダウンロードすることや、技術的な保護手段を回避して複製することは、私的使用目的でも認められていません（著作権法 30条1項）。
- この機能の使い方についての責任は、使った人が負います。
- ニコニコ動画の検索には、公式の「スナップショット検索 API v2」を使っています。

## 仕組み

データベースとファイルの形式は、[docs/spec/omgaudio-format.md](docs/spec/omgaudio-format.md) にまとめています。設計は [docs/design.md](docs/design.md) です。

- 形式を調べるにあたっては、[JSymphonic](https://github.com/brianpipa/jsymphonic)（GPL）の挙動を参考にしました。コードは移植しておらず、すべて独自に書いています。
- SonicStage のファイルは、形式を理解するためだけに解析しました。ソニーのプログラム、DLL、鍵、ファームウェアは、このリポジトリには含まれていません。

## データの出典

- 曲情報: [MusicBrainz](https://musicbrainz.org/)（データは CC0）
- ジャケット: [Cover Art Archive](https://coverartarchive.org/)（画像の権利は各権利者にあります）

## ライセンス

[MIT License](LICENSE)

FFmpeg と yt-dlp はこのソフトに含まれていません。それぞれのライセンスに従って、別に入手してください。
