package core

import (
	"context"
	"errors"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

func TestProfiles(t *testing.T) {
	for gen, want := range map[int]bool{4: true, 5: true, 6: true, 7: true, 3: false, 0: false, 8: false} {
		_, err := ProfileFor(gen)
		if (err == nil) != want {
			t.Errorf("gen %d: %v", gen, err)
		}
	}
	if _, err := ProfileFor(0); !errors.Is(err, ErrUnknownGeneration) {
		t.Errorf("gen 0: %v", err)
	}
	p7, _ := ProfileFor(7)
	p5, _ := ProfileFor(5)
	if !p7.Covers || !p7.AAC || p7.Layout != omg.LayoutExtended || p5.Covers || p5.AAC || p5.Layout != omg.LayoutBasic || p5.ArtistMaxCols != 0 {
		t.Errorf("profiles: %+v %+v", p7, p5)
	}
	aac := &media.Info{Codec: "aac", SampleRate: 44100, Channels: 2, Profile: "LC", BitRate: 128000}
	if PlanFor(aac, false, p7).Mode != ModeAACCopy || PlanFor(aac, false, p5).Mode != ModeMP3Encode {
		t.Errorf("AAC plan: %v / %v", PlanFor(aac, false, p7), PlanFor(aac, false, p5))
	}
	if _, err := NormalizeArtistMax("とても長いアーティスト名です", 0); err != nil {
		t.Errorf("no width limit for older players: %v", err)
	}
}

// An older player gets MP3 only, no cover art, and the basic (JSymphonic) layout without A_WM.
func TestTransferOlderGeneration(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found")
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "OMGAUDIO"), 0o755)
	m4a := filepath.Join(root, "a.m4a")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-ar", "44100", "-ac", "2", "-c:a", "aac", "-b:a", "128k", m4a).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	d, err := device.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := OpenGen(d, 5)
	if err != nil {
		t.Fatal(err)
	}
	album := "X"
	res := lib.AddItems(context.Background(), []AddItem{{Src: m4a, Artist: "とても長いアーティスト名です", Album: &album,
		Cover: testJPEG(color.RGBA{200, 0, 0, 255})}}, AddOptions{}, nil)
	if res[0].Err != nil {
		t.Fatal(res[0].Err)
	}
	if !res[0].Converted || !strings.Contains(res[0].Reason, "MP3") {
		t.Errorf("AAC should be converted to MP3: %+v", res[0])
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	tr := lib.DB.Tracks[res[0].ID]
	if tr.Props[0] != 3 || tr.ContentID == ([24]byte{}) {
		t.Errorf("track: props % x, content ID % x", tr.Props, tr.ContentID)
	}
	omgDir := d.OMG()
	for _, gone := range []string{"A_WM", "20P01", "01TREE36.DAT"} {
		if _, err := os.Stat(filepath.Join(omgDir, gone)); err == nil {
			t.Errorf("%s should not exist on generation 5", gone)
		}
	}
	if omg.IsExtendedDir(omgDir) {
		t.Error("extended layout written")
	}
	if c, _ := lib.TrackCover(res[0].ID); c != nil {
		t.Error("cover embedded")
	}
	if err := lib.SetAlbumCover(res[0].ID, testJPEG(color.RGBA{0, 0, 200, 255})); !errors.Is(err, ErrNoCovers) {
		t.Errorf("SetAlbumCover: %v", err)
	}
	// reopening as generation 5 reads the basic DB back
	lib2, err := OpenGen(d, 5)
	if err != nil || len(lib2.DB.Tracks) != 1 {
		t.Fatalf("reopen: %v %d", err, len(lib2.DB.Tracks))
	}
}
