package core

import (
	"context"
	"image/color"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

func TestSongsAndPlaylists(t *testing.T) {
	lib, srcs := fakeLibrary(t)
	ctx := context.Background()
	a := "A"
	n1, n2 := 1, 2
	red := testJPEG(color.RGBA{200, 0, 0, 255})
	res := lib.AddItems(ctx, []AddItem{
		{Src: srcs[0], Artist: "x", Album: &a, TrackNo: &n2, Cover: red},
		{Src: srcs[1], Artist: "x", Album: &a, TrackNo: &n1, Cover: red},
		{Src: srcs[2], Artist: "y"},
	}, AddOptions{}, nil)
	for _, r := range res {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	if g := lib.GroupedTracks(); g != 2 {
		t.Fatalf("GroupedTracks = %d", g)
	}
	lib.Stage()
	n, err := lib.SplitAlbums()
	if err != nil || n != 1 {
		t.Fatalf("SplitAlbums = %d, %v", n, err)
	}
	if g := lib.GroupedTracks(); g != 0 {
		t.Errorf("still grouped: %d", g)
	}
	ps := lib.Playlists()
	// the playlist keeps the album's order (track numbers 1, 2)
	if len(ps) != 1 || ps[0].Name != "A" || len(ps[0].Tracks) != 2 || ps[0].Tracks[0] != res[1].ID {
		t.Fatalf("playlists = %+v", ps)
	}
	for _, r := range res[:2] {
		if tr := lib.DB.Tracks[r.ID]; tr.Album != tr.Title || tr.TrackNo != 1 {
			t.Errorf("not its own album: %+v", tr)
		}
	}
	// running it again changes nothing
	if n, _ := lib.SplitAlbums(); n != 0 {
		t.Errorf("second split made %d playlists", n)
	}

	// edit one song: new title and its own cover
	blue := testJPEG(color.RGBA{0, 0, 200, 255})
	if err := lib.EditSong(SongEdit{ID: res[2].ID, Title: "Song C", Artist: "z", Cover: blue}); err != nil {
		t.Fatal(err)
	}
	if tr := lib.DB.Tracks[res[2].ID]; tr.Title != "Song C" || tr.Album != "Song C" || tr.Artist != "z" {
		t.Errorf("edited = %+v", tr)
	}
	// same title and artist as another song -> a unique album name
	if err := lib.EditSong(SongEdit{ID: res[0].ID, Title: "Song C", Artist: "z"}); err != nil {
		t.Fatal(err)
	}
	if tr := lib.DB.Tracks[res[0].ID]; tr.Album != "Song C (2)" {
		t.Errorf("duplicate album name: %q", tr.Album)
	}

	// playlists: a second one, move a track into it at the front, then between them
	i, err := lib.CreatePlaylist("B", []int{res[2].ID})
	if err != nil {
		t.Fatal(err)
	}
	uid := lib.Playlists()[i].UID
	if lib.PlaylistIndex(uid) != i {
		t.Errorf("PlaylistIndex")
	}
	if err := lib.MoveBetweenPlaylists(0, i, []int{res[0].ID}, 0); err != nil {
		t.Fatal(err)
	}
	ps = lib.Playlists()
	if len(ps[0].Tracks) != 1 || ps[1].Tracks[0] != res[0].ID || ps[1].Tracks[1] != res[2].ID {
		t.Errorf("after move: %+v", ps)
	}
	// reorder inside one playlist
	if err := lib.MoveBetweenPlaylists(i, i, []int{res[0].ID}, 2); err != nil {
		t.Fatal(err)
	}
	if ps = lib.Playlists(); ps[1].Tracks[1] != res[0].ID {
		t.Errorf("reorder: %+v", ps[1].Tracks)
	}
	// UIDs survive moving playlists
	if err := lib.MovePlaylist(i, 0); err != nil {
		t.Fatal(err)
	}
	if lib.PlaylistIndex(uid) != 0 {
		t.Errorf("uid lost after move")
	}

	if _, err := lib.ApplyStaged(); err != nil {
		t.Fatal(err)
	}
	if err := lib.Commit(); err != nil {
		t.Fatal(err)
	}
	lib2, err := OpenGen(lib.Dev, 7)
	if err != nil {
		t.Fatal(err)
	}
	if p := lib2.DB.AlbumPics[omg.AlbumKey("z", "Song C")]; p.PICP == "" {
		t.Errorf("Song C has no album picture")
	}
	// split tracks got their own album pictures from their embedded covers
	if p := lib2.DB.AlbumPics[lib2.DB.Tracks[res[1].ID].AlbumKey()]; p.PICP == "" {
		t.Errorf("split track has no album picture")
	}
	if len(lib2.DB.Playlists) != 2 || lib2.DB.Playlists[0].Name != "B" {
		t.Errorf("playlists after reopen: %+v", lib2.DB.Playlists)
	}
}
