# WM-Uploader GUI

Wails v2 + React/TypeScript のデスクトップアプリ。DB 処理はルートの `internal/` パッケージを使う（`gui/` はルートの Go モジュールの一部）。

## ビルド

```
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
cd gui
wails build          # -> gui/build/bin/WM-Uploader.exe
wails dev            # 開発用（ホットリロード）
```

実行には ffmpeg / ffprobe が PATH に必要。

## 機能

- 接続中の Walkman（OMGAUDIO のあるドライブ）を自動で検出し、空き容量・曲数を表示
- 曲の一覧（アーティスト → アルバム、ジャケット付き）。チェックした曲を削除できる
- ウィンドウに曲やフォルダをドロップすると転送キューに入る。タイトル・アーティスト（幅 12 まで）・アルバムを編集し、一括設定もできる
- ジャケットは、埋め込み画像 → 同じ名前の画像 → cover.jpg の順に自動で探す。キューの曲に画像をドロップするか、クリックして選ぶと差し替えられる
- 転送・削除の前には必ず自動でバックアップを取る（`%LOCALAPPDATA%\WM-Uploader\backup\`）
