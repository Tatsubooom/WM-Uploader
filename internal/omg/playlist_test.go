package omg

import (
	"reflect"
	"testing"
)

func TestPlaylists(t *testing.T) {
	db := extendedDB()
	db.Playlists = []*Playlist{
		{Name: "通勤", Tracks: []int{3, 1, 99, 3}}, // 99 is missing, the second 3 is a duplicate
		{Name: "空"},
		{Name: "B", Tracks: []int{5, 2}, PICP: "x"},
	}
	files, err := Generate(db)
	if err != nil {
		t.Fatal(err)
	}
	g, ids, recs, keys := groupsOf(t, files["01TREE22.DAT"], files["03GINF22.DAT"])
	if want := [][3]int{{1, 1, 1}, {2, 1, 0}, {3, 1, 3}}; !reflect.DeepEqual(g, want) {
		t.Errorf("GPLB = %v, want %v", g, want)
	}
	if want := []int{3, 1, 5, 2}; !reflect.DeepEqual(ids, want) {
		t.Errorf("TPLB = %v, want %v", ids, want)
	}
	if want := []uint32{4000, 0, 6000}; !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v", keys)
	}
	if len(recs[0]) != 6 || recs[0][0] != (Frame{"TIT2", "通勤"}) || recs[2][4] != (Frame{"PICP", "x"}) {
		t.Errorf("records = %v", recs)
	}
	ti, _ := ParseTable(files[FileTREINF])
	if h, _ := decodeRecord(ti.Class("GTFB").Elements[0x22-1]); h.Key != 10000 {
		t.Errorf("02TREINF key of tree 22 = %d", h.Key)
	}

	// read back: names, order and pictures survive; missing tracks are gone
	dir := t.TempDir()
	if err := WriteDir(dir, files); err != nil {
		t.Fatal(err)
	}
	back, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []*Playlist{{Name: "通勤", Tracks: []int{3, 1}}, {Name: "空"}, {Name: "B", Tracks: []int{5, 2}, PICP: "x"}}
	if !reflect.DeepEqual(back.Playlists, want) {
		for _, p := range back.Playlists {
			t.Logf("%+v", *p)
		}
		t.Errorf("read back mismatch")
	}

	// removing a track drops it from the playlists
	delete(back.Tracks, 5)
	back.RemoveFromPlaylists(5)
	if !reflect.DeepEqual(back.Playlists[2].Tracks, []int{2}) {
		t.Errorf("after remove: %v", back.Playlists[2].Tracks)
	}
}

func TestNoPlaylistsUnchanged(t *testing.T) {
	files, err := Generate(extendedDB())
	if err != nil {
		t.Fatal(err)
	}
	tt, _ := ParseTable(files["01TREE22.DAT"])
	if len(tt.Class("GPLB").Elements) != 0 || len(files["01TREE22.DAT"]) != 0x30+0x10+0x10 {
		t.Errorf("empty tree 22: %d groups, %#x bytes", len(tt.Class("GPLB").Elements), len(files["01TREE22.DAT"]))
	}
}
