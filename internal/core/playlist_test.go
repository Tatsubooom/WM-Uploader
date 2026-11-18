package core

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

func TestPlaylistOps(t *testing.T) {
	db := omg.NewDB()
	for id := 1; id <= 4; id++ {
		db.Tracks[id] = &omg.Track{ID: id, LengthMs: uint32(id * 1000)}
	}
	l := &Library{DB: db}
	if _, err := l.CreatePlaylist("  ", nil); err == nil {
		t.Error("empty name accepted")
	}
	if _, err := l.CreatePlaylist(strings.Repeat("あ", 62), nil); err == nil {
		t.Error("long name accepted")
	}
	if _, err := l.CreatePlaylist("A", []int{9}); err == nil {
		t.Error("missing track accepted")
	}
	a, _ := l.CreatePlaylist("A", []int{2, 1, 2})
	b, _ := l.CreatePlaylist("B", nil)
	c, _ := l.CreatePlaylist("C", []int{4})
	if err := l.AddToPlaylist(a, []int{1, 3}); err != nil {
		t.Fatal(err)
	}
	if err := l.MovePlaylist(c, 0); err != nil {
		t.Fatal(err)
	}
	if err := l.RenamePlaylist(2, "BB"); err != nil {
		t.Fatal(err)
	}
	_ = b
	ps := l.Playlists()
	got := []string{ps[0].Name, ps[1].Name, ps[2].Name}
	if !reflect.DeepEqual(got, []string{"C", "A", "BB"}) || !reflect.DeepEqual(ps[1].Tracks, []int{2, 1, 3}) || ps[1].LengthMs != 6000 {
		t.Errorf("playlists = %+v", ps)
	}
	if err := l.DeletePlaylist(0); err != nil || len(l.DB.Playlists) != 2 || l.DB.Playlists[0].Name != "A" {
		t.Errorf("delete: %v %+v", err, l.Playlists())
	}
}
