// Command wmcli transfers music to a Sony NW-S706F (Generation 7) Walkman
// over USB mass storage, without SonicStage or drivers.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/archive"
	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
	"github.com/Tatsubooom/WM-Uploader/internal/source"
)

const usage = `wmcli - NW-S706F 転送ツール

使い方:
  wmcli devices                       接続中の Walkman を一覧表示（機種・世代つき）
  wmcli info    [-d D:]               機種・世代と、使える機能を表示
  wmcli gen     [-d D:] N             世代を指定して記憶する（4〜7。0 で自動判定に戻す）
  wmcli ls      [-d D:]               曲の一覧
  wmcli add     [-d D:] [-n] [-artist A] FILE...  曲を転送（-n: 予定だけ表示）
                アーティスト名は全角6/半角12文字まで。省略すると Unknown
  wmcli rm      [-d D:] ID...         曲を削除
  wmcli set     [-d D:] [-title T] [-artist A] [-album B] [-genre G] ID  タグを変更
  wmcli art     [-d D:] [-mode track|album|both] ID IMAGE  ジャケットを設定（-rm で削除）
                track: OMA に 200x200 を埋め込み / album: 20P フォルダに 200/96/32 + 03GINF01
  wmcli pl      [-d D:] ls|new|add|set|rename|mv|del ...  プレイリスト（wmcli pl で詳細）
  wmcli rebuild [-d D:]               DB を書き直す（SonicStage 形式・マウントログ付き）
  wmcli backup  [-d D:]               OMGAUDIO をバックアップ
  wmcli backups [-d D:]               バックアップの一覧
  wmcli restore [-d D:] NAME          バックアップから復元
  wmcli search  [-site youtube|nico] [-count N] 語句|URL
                曲を検索（URL ならその動画・プレイリスト・ポストの中身。X は URL のみ）
  wmcli fetch   [-o DIR] [-split] [-cookies firefox|edge|chrome] [-add [-d D:] [-artist A] [-album B]] URL|ID...
                yt-dlp で音声をダウンロード（m4a 優先、既定の保存先は Music\WM-Uploader）
                -add: そのまま Walkman に転送（タイトルは動画の情報から、ジャケットはサムネイル）

DB を書き換える操作（add / rm / set / pl / restore など）の前には、必ず自動でバックアップします。
バックアップ先: %LOCALAPPDATA%\WM-Uploader\backup\<ボリュームシリアル>\
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	drive := fs.String("d", "", "Walkman のドライブ (例: D:)")
	dry := fs.Bool("n", false, "dry run")
	kbps := fs.Int("kbps", 320, "変換が必要なときの MP3 ビットレート")
	preferMP3 := fs.Bool("mp3", false, "add: 変換が必要なとき AAC ではなく MP3 にする")
	rmArt := fs.Bool("rm", false, "art: ジャケットを削除")
	artMode := fs.String("mode", "both", "art: track / album / both")
	count := fs.Int("count", 15, "search: 件数")
	outDir := fs.String("o", "", "fetch: 保存先フォルダ")
	fetchAdd := fs.Bool("add", false, "fetch: ダウンロード後に Walkman へ転送")
	split := fs.Bool("split", false, "fetch: チャプターのある動画を曲ごとに分ける")
	site := fs.String("site", "youtube", "search: youtube / nico")
	cookies := fs.String("cookies", "", "search/fetch: ログイン情報を使うブラウザ（X で必要なことがある）")
	var edit core.TagEdit
	strFlag := func(name string, dst **string) {
		fs.Func(name, name+" を変更", func(v string) error { *dst = &v; return nil })
	}
	strFlag("title", &edit.Title)
	strFlag("artist", &edit.Artist)
	strFlag("album", &edit.Album)
	strFlag("genre", &edit.Genre)
	fs.Parse(args)

	var err error
	switch cmd {
	case "devices":
		err = cmdDevices()
	case "ls":
		err = withDevice(*drive, cmdLs)
	case "info":
		err = withDevice(*drive, cmdInfo)
	case "gen":
		err = withDevice(*drive, func(d *device.Device) error { return cmdGen(d, fs.Args()) })
	case "add":
		err = withDevice(*drive, func(d *device.Device) error {
			return cmdAdd(d, fs.Args(), *dry, *kbps, edit.Artist, *preferMP3)
		})
	case "rm":
		err = withDevice(*drive, func(d *device.Device) error { return cmdRm(d, fs.Args()) })
	case "set":
		err = withDevice(*drive, func(d *device.Device) error { return cmdSet(d, fs.Args(), edit) })
	case "art":
		err = withDevice(*drive, func(d *device.Device) error { return cmdArt(d, fs.Args(), *artMode, *rmArt) })
	case "pl":
		err = withDevice(*drive, func(d *device.Device) error { return cmdPlaylist(d, fs.Args()) })
	case "rebuild":
		err = withDevice(*drive, cmdRebuild)
	case "backup":
		err = withDevice(*drive, func(d *device.Device) error { _, err := backup(d); return err })
	case "backups":
		err = withDevice(*drive, cmdBackups)
	case "restore":
		err = withDevice(*drive, func(d *device.Device) error { return cmdRestore(d, fs.Args()) })
	case "search":
		err = cmdSearch(*site, strings.Join(fs.Args(), " "), *count, *cookies)
	case "fetch":
		err = cmdFetch(fs.Args(), *outDir, *fetchAdd, *split, *drive, edit, *cookies)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "不明なコマンド: %s\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "エラー:", err)
		os.Exit(1)
	}
}

func withDevice(drive string, f func(*device.Device) error) error {
	var d *device.Device
	var err error
	if drive != "" {
		d, err = device.Open(drive)
	} else {
		d, err = device.Auto()
	}
	if err != nil {
		return err
	}
	return f(d)
}

func cmdDevices() error {
	ds, err := device.Find()
	if err != nil {
		return err
	}
	if len(ds) == 0 {
		fmt.Println("Walkman は見つかりませんでした")
	}
	for _, d := range ds {
		fmt.Println(d)
		fmt.Println("  " + describe(core.Identify(d)))
	}
	return nil
}

func fmtMs(ms uint32) string {
	s := ms / 1000
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func cmdLs(d *device.Device) error {
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	var total uint32
	for _, t := range lib.DB.SortedTracks() {
		total += t.LengthMs
		missing := ""
		if _, err := os.Stat(filepath.Join(d.OMG(), omg.OMAPath(t.ID))); err != nil {
			missing = "  [OMAなし]"
		}
		no := ""
		if t.TrackNo > 0 {
			no = fmt.Sprintf("%2d. ", t.TrackNo)
		}
		fmt.Printf("%4d  %6s  %s%s / %s / %s  [%x]%s\n", t.ID, fmtMs(t.LengthMs), no, t.Title, t.Artist, t.Album, t.Props, missing)
	}
	fmt.Printf("%d 曲, 合計 %s\n", len(lib.DB.Tracks), fmtMs(total))
	return nil
}

func backup(d *device.Device) (string, error) {
	root, err := device.BackupRoot()
	if err != nil {
		return "", err
	}
	snap, err := device.Backup(d, root)
	if err != nil {
		return "", err
	}
	fmt.Println("バックアップ:", snap)
	return snap, nil
}

func expandArgs(args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		ms, err := filepath.Glob(a)
		if err != nil {
			return nil, err
		}
		if len(ms) == 0 {
			return nil, fmt.Errorf("ファイルがありません: %s", a)
		}
		for _, m := range ms {
			st, err := os.Stat(m)
			if err != nil || st.IsDir() {
				continue
			}
			if strings.EqualFold(filepath.Ext(m), ".zip") {
				root, err := source.DefaultDir()
				if err != nil {
					return nil, err
				}
				dir, files, err := archive.Extract(m, filepath.Join(root, "imports"))
				if err != nil {
					return nil, fmt.Errorf("%s: %w", filepath.Base(m), err)
				}
				fmt.Printf("展開: %s → %s（%d 曲）\n", filepath.Base(m), dir, len(files))
				out = append(out, files...)
				continue
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func cmdAdd(d *device.Device, args []string, dry bool, kbps int, artistFlag *string, preferMP3 bool) error {
	artist := ""
	if artistFlag != nil {
		artist = *artistFlag
	}
	if err := media.Available(); err != nil {
		return err
	}
	files, err := expandArgs(args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("転送するファイルを指定してください")
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	if _, err := lib.NormalizeArtist(artist); err != nil { // the width limit depends on the model
		return err
	}
	if !dry {
		if _, err := backup(d); err != nil {
			return err
		}
	}
	ctx := context.Background()
	results := lib.Add(ctx, files, core.AddOptions{TranscodeKbps: kbps, DryRun: dry, Artist: artist, PreferMP3: preferMP3}, func(r core.AddResult) {
		if r.Err != nil {
			fmt.Printf("  失敗  %s: %v\n", filepath.Base(r.Src), r.Err)
			return
		}
		conv := ""
		if r.Converted {
			conv = "  (" + r.Reason + ")"
		}
		fmt.Printf("  #%-4d %s  [%s]%s\n", r.ID, r.Title, r.Stream, conv)
	})
	ok := 0
	for _, r := range results {
		if r.Err == nil {
			ok++
		}
	}
	if dry {
		fmt.Printf("dry run: %d/%d 曲を転送予定（何も書き込んでいません）\n", ok, len(results))
		return nil
	}
	if ok == 0 {
		return fmt.Errorf("転送できた曲がありません")
	}
	if err := lib.Commit(); err != nil {
		lib.RollbackOMA(results)
		return fmt.Errorf("DB の書き込みに失敗しました（追加した OMA は削除済み）: %w", err)
	}
	fmt.Printf("%d/%d 曲を転送しました。「ハードウェアの安全な取り外し」をしてから抜いてください。\n", ok, len(results))
	return nil
}

func cmdRm(d *device.Device, args []string) error {
	var ids []int
	for _, a := range args {
		n, err := strconv.Atoi(a)
		if err != nil {
			return fmt.Errorf("曲ID が不正です: %s", a)
		}
		ids = append(ids, n)
	}
	if len(ids) == 0 {
		return fmt.Errorf("削除する曲ID を指定してください（wmcli ls で確認できます）")
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	if _, err := backup(d); err != nil {
		return err
	}
	if err := lib.Remove(ids); err != nil {
		return err
	}
	fmt.Printf("%d 曲を削除しました\n", len(ids))
	return nil
}

func cmdBackups(d *device.Device) error {
	root, err := device.BackupRoot()
	if err != nil {
		return err
	}
	ss, err := device.Snapshots(d, root)
	if err != nil {
		return err
	}
	fmt.Println(filepath.Join(root, d.ID(), "snapshots"))
	for _, s := range ss {
		fmt.Println("  " + s)
	}
	return nil
}

func cmdRestore(d *device.Device, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("復元するバックアップ名を 1 つ指定してください（wmcli backups）")
	}
	root, err := device.BackupRoot()
	if err != nil {
		return err
	}
	name := strings.TrimSpace(args[0])
	if _, err := backup(d); err != nil { // so the restore itself can be undone
		return err
	}
	if err := device.Restore(d, root, name); err != nil {
		return err
	}
	fmt.Println("復元しました:", name)
	return nil
}

func cmdArt(d *device.Device, args []string, mode string, remove bool) error {
	if (remove && len(args) != 1) || (!remove && len(args) != 2) {
		return fmt.Errorf("使い方: wmcli art [-mode track|album|both] ID IMAGE / wmcli art -rm [-mode ...] ID")
	}
	track := mode == "track" || mode == "both"
	album := mode == "album" || mode == "both"
	if !track && !album {
		return fmt.Errorf("-mode は track / album / both のいずれかです")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("曲ID が不正です: %s", args[0])
	}
	var src []byte
	if !remove {
		if src, err = os.ReadFile(args[1]); err != nil {
			return err
		}
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	if _, err := backup(d); err != nil {
		return err
	}
	if track {
		if err := lib.SetTrackCover(id, src); err != nil {
			return err
		}
	}
	if album {
		if remove {
			err = lib.ClearAlbumThumbs(id)
		} else {
			err = lib.SetAlbumThumbs(id, src)
		}
		if err != nil {
			return err
		}
		if err := lib.Commit(); err != nil {
			return err
		}
	}
	verb := "設定"
	if remove {
		verb = "削除"
	}
	fmt.Printf("#%d のジャケットを%sしました（%s）\n", id, verb, mode)
	return nil
}

func cmdSet(d *device.Device, args []string, e core.TagEdit) error {
	if len(args) != 1 {
		return fmt.Errorf("使い方: wmcli set [-title T] [-artist A] [-album B] [-genre G] ID")
	}
	if e.Title == nil && e.Artist == nil && e.Album == nil && e.Genre == nil {
		return fmt.Errorf("変更する項目を指定してください")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("曲ID が不正です: %s", args[0])
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	if _, err := backup(d); err != nil {
		return err
	}
	if err := lib.SetTags(id, e); err != nil {
		return err
	}
	if err := lib.Commit(); err != nil {
		return err
	}
	t := lib.DB.Tracks[id]
	fmt.Printf("#%d: %s / %s / %s / %s\n", id, t.Title, t.Artist, t.Album, t.Genre)
	return nil
}

func cmdRebuild(d *device.Device) error {
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	if _, err := backup(d); err != nil {
		return err
	}
	if err := lib.Commit(); err != nil {
		return err
	}
	fmt.Printf("DB を書き直しました（%d 曲）\n", len(lib.DB.Tracks))
	return nil
}
