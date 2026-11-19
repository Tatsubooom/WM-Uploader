package core

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

func testJPEG(c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func fakeLibrary(t *testing.T) (*Library, []string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found")
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "OMGAUDIO"), 0o755)
	var srcs []string
	for i, f := range []string{"440", "550", "660"} {
		p := filepath.Join(root, "s"+f+".mp3")
		out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=frequency="+f+":duration=2",
			"-ar", "44100", "-ac", "2", "-b:a", "128k", "-c:a", "libmp3lame", "-metadata", "title=t"+string(rune('1'+i)), p).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v %s", err, out)
		}
		srcs = append(srcs, p)
	}
	d, err := device.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := OpenGen(d, 7)
	if err != nil {
		t.Fatal(err)
	}
	return lib, srcs
}

func TestAlbumCoverMoveAndFill(t *testing.T) {
	lib, srcs := fakeLibrary(t)
	ctx := context.Background()
	a, b := "A", "B"
	n1, n2, n3 := 1, 2, 1
	red := testJPEG(color.RGBA{200, 0, 0, 255})
	// album A: track 1 without cover, track 2 with cover; album B: one track without cover
	res := lib.AddItems(ctx, []AddItem{
		{Src: srcs[0], Artist: "x", Album: &a, TrackNo: &n1},
		{Src: srcs[1], Artist: "x", Album: &a, TrackNo: &n2},
		{Src: srcs[2], Artist: "y", Album: &b, TrackNo: &n3},
	}, AddOptions{}, nil)
	for _, r := range res {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if err := lib.SetTrackCover(res[1].ID, red); err != nil {
		t.Fatal(err)
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	// the album without thumbnails got them from its lowest-numbered track that has a cover
	pa, ok := lib.DB.AlbumPics[omg.AlbumKey("x", "A")]
	if !ok || pa.PICP == "" {
		t.Fatalf("album A thumbnails not filled: %+v", lib.DB.AlbumPics)
	}
	if _, ok := lib.DB.AlbumPics[omg.AlbumKey("y", "B")]; ok {
		t.Errorf("album B has no cover, should have no thumbnails")
	}
	// covers are framed: the corner pixel is white
	c, _ := lib.TrackCover(res[1].ID)
	img, err := jpeg.Decode(bytes.NewReader(c))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, bl, _ := img.At(0, 0).RGBA(); r>>8 < 200 || g>>8 < 200 || bl>>8 < 200 {
		t.Errorf("corner pixel not white: %d %d %d", r>>8, g>>8, bl>>8)
	}
	if img.Bounds().Dx() != 200 {
		t.Errorf("cover size %v", img.Bounds())
	}
	// move track 1 of A into album B: numbered after B's last track, artist/album of B
	if err := lib.MoveTracks([]int{res[0].ID}, res[2].ID); err != nil {
		t.Fatal(err)
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	moved := lib.DB.Tracks[res[0].ID]
	if moved.Album != "B" || moved.Artist != "y" || moved.TrackNo != 2 {
		t.Errorf("moved = %+v", moved)
	}
	// reopen from disk: the move and the track number survive
	lib2, err := OpenGen(lib.Dev, 7)
	if err != nil {
		t.Fatal(err)
	}
	if t2 := lib2.DB.Tracks[res[0].ID]; t2.Album != "B" || t2.TrackNo != 2 {
		t.Errorf("after reopen = %+v", t2)
	}
	// album cover for B sets every track's cover and B's thumbnails
	if err := lib2.SetAlbumCover(res[2].ID, testJPEG(color.RGBA{0, 0, 200, 255})); err != nil {
		t.Fatal(err)
	}
	if err := lib2.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{res[0].ID, res[2].ID} {
		if c, _ := lib2.TrackCover(id); c == nil {
			t.Errorf("#%d has no cover", id)
		}
	}
	if _, ok := lib2.DB.AlbumPics[omg.AlbumKey("y", "B")]; !ok {
		t.Errorf("album B thumbnails missing")
	}
}
