package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/source"
)

func fmtSec(s int) string {
	if s <= 0 {
		return "  -:--"
	}
	return fmt.Sprintf("%3d:%02d", s/60, s%60)
}

func cmdSearch(site, q string, n int, cookies string) error {
	y, err := source.Find()
	if err != nil {
		return err
	}
	y.CookiesFrom = cookies
	if site == "nico" {
		site = source.SiteNiconico
	}
	items, err := y.Search(context.Background(), site, q, n)
	if err != nil {
		return err
	}
	for _, it := range items {
		live := ""
		if it.Live {
			live = "  [ライブ配信: 取得不可]"
		}
		if it.Count > 1 {
			live += fmt.Sprintf("  [%d 本]", it.Count)
		}
		id := it.ID
		if it.Site == source.SiteX {
			id = it.URL // an X post is fetched by its URL
		}
		fmt.Printf("%-11s %s  %s  — %s%s\n", id, fmtSec(it.Duration), it.Title, it.Channel, live)
	}
	fmt.Printf("%d 件。取得: wmcli fetch ID|URL...\n", len(items))
	return nil
}

// fetched is one track to transfer: a whole download or one chapter of it.
type fetched struct {
	path, title, album string
	no                 int
}

func cmdFetch(args []string, dir string, add, split bool, drive string, edit core.TagEdit, cookies string) error {
	if len(args) == 0 {
		return fmt.Errorf("URL か動画 ID を指定してください")
	}
	y, err := source.Find()
	if err != nil {
		return err
	}
	y.CookiesFrom = cookies
	if dir == "" {
		if dir, err = source.DefaultDir(); err != nil {
			return err
		}
	}
	artist := ""
	if edit.Artist != nil {
		artist = *edit.Artist
	}
	if add {
		// the model's own width limit is checked when transferring
		if _, err := core.NormalizeArtistMax(artist, 0); err != nil {
			return err
		}
		if err := media.Available(); err != nil {
			return err
		}
	}
	ctx := context.Background()
	var downloads []fetched
	for _, a := range args {
		fmt.Printf("ダウンロード中: %s\n", a)
		ds, err := y.Fetch(ctx, source.VideoURL(a), dir, func(p source.Progress) {
			if p.Fraction >= 0 {
				fmt.Printf("\r  %5.1f%%", p.Fraction*100)
			}
		})
		fmt.Print("\r")
		if err != nil {
			fmt.Printf("  失敗: %v\n", err)
			continue
		}
		for _, d := range ds {
			f := fetched{path: d.Audio, title: strings.TrimSuffix(filepath.Base(d.Audio), filepath.Ext(d.Audio))}
			if d.Info != nil {
				f.title, f.album = d.Info.SongTitle(), strings.TrimSpace(d.Info.Album)
			}
			if f.album == "" {
				f.album = f.title
			}
			if edit.Album != nil {
				f.album = *edit.Album
			}
			if split {
				parts, err := source.SplitChapters(ctx, d)
				if err != nil {
					fmt.Printf("  チャプター分割に失敗: %v\n", err)
				}
				if len(parts) > 0 {
					fmt.Printf("  %s を %d 曲に分割（アルバム: %s）\n", filepath.Base(d.Audio), len(parts), f.album)
					for _, p := range parts {
						fmt.Printf("    %02d %s\n", p.No, p.Title)
						downloads = append(downloads, fetched{path: p.Path, title: p.Title, album: f.album, no: p.No})
					}
					continue
				}
			}
			fmt.Printf("  %s  (%s)\n", d.Audio, f.title)
			downloads = append(downloads, f)
		}
	}
	if len(downloads) == 0 {
		return fmt.Errorf("ダウンロードできた曲がありません")
	}
	if !add {
		return nil
	}
	return withDevice(drive, func(dev *device.Device) error {
		lib, err := core.Open(dev)
		if err != nil {
			return err
		}
		if _, err := backup(dev); err != nil {
			return err
		}
		var items []core.AddItem
		for _, d := range downloads {
			t, al := d.title, d.album
			it := core.AddItem{Src: d.path, Artist: artist, Title: &t, Album: &al}
			if d.no > 0 {
				no := d.no
				it.TrackNo = &no
			}
			if in, err := media.Probe(ctx, d.path); err == nil {
				it.Cover = core.FindCover(ctx, d.path, in)
			}
			items = append(items, it)
		}
		if err := lib.CheckFits(items); err != nil {
			return err
		}
		results := lib.AddItems(ctx, items, core.AddOptions{}, func(i int, r core.AddResult) {
			if r.Err != nil {
				fmt.Printf("  転送失敗  %s: %v\n", filepath.Base(r.Src), r.Err)
				return
			}
			fmt.Printf("  #%-4d %s  [%s]\n", r.ID, r.Title, r.Stream)
		})
		ok := 0
		for _, r := range results {
			if r.Err == nil {
				ok++
			}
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
	})
}
