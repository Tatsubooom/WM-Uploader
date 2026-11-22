package core

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Staged edits change only the model until ApplyStaged + Commit; removed IDs are not reused by
// tracks added in the same transfer.
func TestStagedEdits(t *testing.T) {
	lib, srcs := fakeLibrary(t)
	ctx := context.Background()
	a, b := "A", "B"
	res := lib.AddItems(ctx, []AddItem{
		{Src: srcs[0], Artist: "x", Album: &a},
		{Src: srcs[1], Artist: "x", Album: &a},
		{Src: srcs[2], Artist: "y", Album: &b},
	}, AddOptions{}, nil)
	for _, r := range res {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	omaPath := func(id int) string { return filepath.Join(lib.Dev.OMG(), omg.OMAPath(id)) }
	stat := func(id int) os.FileInfo {
		st, err := os.Stat(omaPath(id))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	before := stat(res[2].ID).ModTime()
	dbBefore, _ := os.ReadFile(filepath.Join(lib.Dev.OMG(), "04CNTINF.DAT"))

	lib.Stage()
	if err := lib.MoveTracks([]int{res[0].ID}, res[2].ID); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetAlbumCover(res[2].ID, testJPEG(color.RGBA{0, 0, 200, 255})); err != nil {
		t.Fatal(err)
	}
	if err := lib.Remove([]int{res[1].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.CreatePlaylist("P", []int{res[2].ID, res[0].ID}); err != nil {
		t.Fatal(err)
	}
	// nothing written yet; the model and the staged cover are visible
	if st := stat(res[2].ID); !st.ModTime().Equal(before) {
		t.Errorf("OMA rewritten while staged")
	}
	if _, err := os.Stat(omaPath(res[1].ID)); err != nil {
		t.Errorf("removed OMA deleted while staged: %v", err)
	}
	if now, _ := os.ReadFile(filepath.Join(lib.Dev.OMG(), "04CNTINF.DAT")); string(now) != string(dbBefore) {
		t.Errorf("DB written while staged")
	}
	if c, _ := lib.TrackCover(res[0].ID); c == nil {
		t.Errorf("staged cover not visible")
	}
	if m := lib.DB.Tracks[res[0].ID]; m.Album != "B" || m.Artist != "y" {
		t.Errorf("model not moved: %+v", m)
	}

	// a failed edit is undone with a checkpoint
	restore := lib.Checkpoint()
	lib.DB.Tracks[res[2].ID].Title = "broken"
	restore()
	if lib.DB.Tracks[res[2].ID].Title == "broken" {
		t.Errorf("checkpoint not restored")
	}

	removed, err := lib.ApplyStaged()
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != res[1].ID {
		t.Fatalf("removed = %v", removed)
	}
	// a track added in the same transfer must not take the removed ID
	add := lib.AddItems(ctx, []AddItem{{Src: srcs[1], Artist: "x", Album: &a}}, AddOptions{}, nil)
	if add[0].Err != nil {
		t.Fatal(add[0].Err)
	}
	if add[0].ID == res[1].ID {
		t.Fatalf("new track reused removed ID %d", add[0].ID)
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteOMA(removed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(omaPath(res[1].ID)); !os.IsNotExist(err) {
		t.Errorf("removed OMA still there")
	}

	lib2, err := OpenGen(lib.Dev, 7)
	if err != nil {
		t.Fatal(err)
	}
	if m := lib2.DB.Tracks[res[0].ID]; m == nil || m.Album != "B" || m.Artist != "y" || m.TrackNo == 0 {
		t.Errorf("after reopen: %+v", m)
	}
	if _, ok := lib2.DB.Tracks[res[1].ID]; ok {
		t.Errorf("removed track still in DB")
	}
	for _, id := range []int{res[0].ID, res[2].ID} {
		if c, _ := lib2.TrackCover(id); c == nil {
			t.Errorf("#%d has no cover after apply", id)
		}
	}
	if p := lib2.DB.AlbumPics[omg.AlbumKey("y", "B")]; p.PICP == "" || p.PICP == pendingPic {
		t.Errorf("album B thumbnails = %+v", p)
	}
	if len(lib2.DB.Playlists) != 1 || len(lib2.DB.Playlists[0].Tracks) != 2 {
		t.Errorf("playlists = %+v", lib2.DB.Playlists)
	}
}
