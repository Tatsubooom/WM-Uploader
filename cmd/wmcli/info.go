package main

import (
	"fmt"
	"strconv"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
)

var sourceLabel = map[string]string{
	"user": "手動で選択",
	"usb":  "USB の製品 ID から判定",
	"key":  "鍵ファイル DvID.DAT があるため",
	"db":   "SonicStage 形式のデータベースから判定",
	"":     "判定できませんでした",
}

// describe returns a one-line description of the player's model and generation.
func describe(id core.Identity) string {
	model := id.Model
	if model == "" {
		model = "機種不明"
	}
	gen := "世代不明"
	if id.Gen != 0 {
		gen = fmt.Sprintf("第%d世代", id.Gen)
	}
	s := fmt.Sprintf("%s・%s（%s）", model, gen, sourceLabel[id.Source])
	if id.PID != 0 {
		s += fmt.Sprintf(" [USB %04X:%04X %s]", id.VID, id.PID, id.USB)
	}
	return s
}

func cmdInfo(d *device.Device) error {
	id := core.Identify(d)
	fmt.Println(d)
	fmt.Println("  " + describe(id))
	p, err := core.ProfileFor(id.Gen)
	if err != nil {
		fmt.Println("  " + err.Error())
		return nil
	}
	yes := map[bool]string{true: "あり", false: "なし"}
	fmt.Printf("  ジャケット: %s / AAC: %s（なしの機種は MP3 に変換） / アーティスト名の幅: ", yes[p.Covers], yes[p.AAC])
	if p.ArtistMaxCols > 0 {
		fmt.Printf("%d まで\n", p.ArtistMaxCols)
	} else {
		fmt.Println("制限なし（61 文字まで）")
	}
	return nil
}

func cmdGen(d *device.Device, args []string) error {
	if len(args) != 1 {
		fmt.Println("使い方: wmcli gen [-d D:] N   （N = 4〜7。0 で選択を消して自動判定に戻す）")
		for g := core.MinGen; g <= core.MaxGen; g++ {
			fmt.Printf("  %d: %s\n", g, core.GenExamples[g])
		}
		return nil
	}
	g, err := strconv.Atoi(args[0])
	if err != nil || (g != 0 && (g < core.MinGen || g > core.MaxGen)) {
		return fmt.Errorf("世代は %d〜%d で指定してください（0 で自動判定）", core.MinGen, core.MaxGen)
	}
	if err := d.SaveGeneration(g); err != nil {
		return err
	}
	fmt.Println(describe(core.Identify(d)))
	return nil
}
