package main

import (
	"fmt"
	"strconv"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
)

const plUsage = `使い方:
  wmcli pl ls                    プレイリストの一覧（中身の曲も表示）
  wmcli pl new NAME [ID...]      作成（曲ID は省略可）
  wmcli pl add N ID...           N 番目に曲を追加（入っている曲は飛ばす）
  wmcli pl set N ID...           N 番目の曲と順番を置き換え
  wmcli pl rename N NAME         名前を変更
  wmcli pl mv N POS              N 番目を POS 番目へ移動
  wmcli pl del N                 削除（曲は Walkman に残る）`

func atoiList(ss []string) ([]int, error) {
	var out []int
	for _, s := range ss {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, fmt.Errorf("数値が不正です: %s", s)
		}
		out = append(out, n)
	}
	return out, nil
}

func cmdPlaylist(d *device.Device, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", plUsage)
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	sub, rest := args[0], args[1:]
	if sub == "ls" {
		ps := lib.Playlists()
		if len(ps) == 0 {
			fmt.Println("プレイリストはありません")
		}
		for _, p := range ps {
			note := ""
			if len(p.Tracks) == 0 {
				note = " ※空のプレイリストは本体に表示されません"
			}
			fmt.Printf("%d. %s（%d 曲, %s）%s\n", p.Index+1, p.Name, len(p.Tracks), fmtMs(p.LengthMs), note)
			for _, id := range p.Tracks {
				t := lib.DB.Tracks[id]
				fmt.Printf("     #%-4d %s / %s\n", id, t.Title, t.Artist)
			}
		}
		return nil
	}
	index := func() (int, error) {
		if len(rest) == 0 {
			return 0, fmt.Errorf("%s", plUsage)
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil {
			return 0, fmt.Errorf("プレイリスト番号が不正です: %s", rest[0])
		}
		return n - 1, nil
	}
	var msg string
	switch sub {
	case "new":
		if len(rest) == 0 {
			return fmt.Errorf("%s", plUsage)
		}
		ids, err := atoiList(rest[1:])
		if err != nil {
			return err
		}
		i, err := lib.CreatePlaylist(rest[0], ids)
		if err != nil {
			return err
		}
		msg = fmt.Sprintf("%d. %s を作りました", i+1, lib.DB.Playlists[i].Name)
	case "add", "set":
		i, err := index()
		if err != nil {
			return err
		}
		ids, err := atoiList(rest[1:])
		if err != nil {
			return err
		}
		if sub == "add" {
			err = lib.AddToPlaylist(i, ids)
		} else {
			err = lib.SetPlaylistTracks(i, ids)
		}
		if err != nil {
			return err
		}
		msg = fmt.Sprintf("%s: %d 曲", lib.DB.Playlists[i].Name, len(lib.DB.Playlists[i].Tracks))
	case "rename":
		i, err := index()
		if err != nil {
			return err
		}
		if len(rest) != 2 {
			return fmt.Errorf("%s", plUsage)
		}
		if err := lib.RenamePlaylist(i, rest[1]); err != nil {
			return err
		}
		msg = "名前を変更しました"
	case "mv":
		i, err := index()
		if err != nil {
			return err
		}
		if len(rest) != 2 {
			return fmt.Errorf("%s", plUsage)
		}
		to, err := strconv.Atoi(rest[1])
		if err != nil {
			return fmt.Errorf("移動先が不正です: %s", rest[1])
		}
		if err := lib.MovePlaylist(i, to-1); err != nil {
			return err
		}
		msg = "移動しました"
	case "del":
		i, err := index()
		if err != nil {
			return err
		}
		if err := lib.DeletePlaylist(i); err != nil {
			return err
		}
		msg = "削除しました"
	default:
		return fmt.Errorf("不明なサブコマンド: %s\n%s", sub, plUsage)
	}
	if _, err := backup(d); err != nil {
		return err
	}
	if err := lib.Commit(); err != nil {
		return err
	}
	fmt.Println(msg)
	return nil
}
