package omg

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = "testdata/jsymphonic_1track"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := ReadFile(fixture, name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every DB file written by JSymphonic must survive Parse -> Encode unchanged.
func TestTableRoundTrip(t *testing.T) {
	for _, name := range DBFiles() {
		b := readFixture(t, name)
		tbl, err := ParseTable(b)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := tbl.Encode(); !bytes.Equal(got, b) {
			t.Errorf("%s: re-encoded bytes differ (len %d vs %d) at %#x", name, len(got), len(b), firstDiff(got, b))
		}
	}
}

func TestReadFixture(t *testing.T) {
	db, err := Read(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(db.Tracks) != 1 {
		t.Fatalf("tracks = %d", len(db.Tracks))
	}
	tr := db.Tracks[1]
	if tr.Title != "." || tr.Artist != "Music" || tr.Album != "yt-dlp" || tr.LengthMs != 185000 {
		t.Errorf("unexpected track %+v", tr)
	}
	if tr.Protect != ProtectNone || tr.Props != [4]byte{0x03, 0x90, 0xDD, 0x10} {
		t.Errorf("protect/props = %#x %x", tr.Protect, tr.Props)
	}
}

// Files whose layout does not depend on JSymphonic's naming/key quirks must be byte-identical.
func TestGenerateMatchesJSymphonic(t *testing.T) {
	db, err := Read(fixture)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Generate(db)
	if err != nil {
		t.Fatal(err)
	}
	identical := []string{FileGTRLST, FileTREINF, FileCNTINF, FileCIDLST,
		"01TREE01.DAT", "01TREE02.DAT", "01TREE03.DAT", "01TREE04.DAT", "01TREE22.DAT", "01TREE2D.DAT",
		"03GINF22.DAT"}
	for _, name := range identical {
		want := readFixture(t, name)
		if got := files[name]; !bytes.Equal(got, want) {
			t.Errorf("%s differs at %#x (len %d vs %d)", name, firstDiff(got, want), len(got), len(want))
		}
	}
	// 03GINFxx: same structure; we intentionally write the real album name and correct keys.
	for _, name := range []string{"03GINF01.DAT", "03GINF02.DAT", "03GINF03.DAT", "03GINF04.DAT", "03GINF2D.DAT"} {
		want, _ := ParseTable(readFixture(t, name))
		got, err := ParseTable(files[name])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wc, gc := want.Class("GPFB"), got.Class("GPFB")
		if len(wc.Elements) != len(gc.Elements) || wc.Size != gc.Size || len(files[name]) != len(readFixture(t, name)) {
			t.Errorf("%s: shape differs", name)
		}
	}
	ginf01 := mustGroups(t, files["03GINF01.DAT"])
	if ginf01[0][0].Text != "yt-dlp" || ginf01[0][1].Text != "Music" {
		t.Errorf("03GINF01 album = %+v", ginf01[0])
	}
}

func mustGroups(t *testing.T, b []byte) [][]Frame {
	t.Helper()
	tbl, err := ParseTable(b)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]Frame
	for _, e := range tbl.Class("GPFB").Elements {
		_, f := decodeRecord(e)
		out = append(out, f)
	}
	return out
}

func treeOrder(t *testing.T, b []byte) (groups [][3]int, ids []int) {
	t.Helper()
	tbl, err := ParseTable(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tbl.Class("GPLB").Elements {
		groups = append(groups, [3]int{int(be.Uint16(e)), int(be.Uint16(e[2:]) >> 8), int(be.Uint16(e[4:]))})
	}
	for _, e := range tbl.Class("TPLB").Elements {
		ids = append(ids, int(be.Uint16(e)))
	}
	return
}

func TestGenerateTrees(t *testing.T) {
	db := NewDB()
	add := func(id int, artist, album, title string, no int, ms uint32) {
		db.Tracks[id] = &Track{ID: id, Artist: artist, Album: album, Title: title, TrackNo: no, LengthMs: ms,
			Protect: ProtectNone, Props: [4]byte{3, 0x80, 0xDD, 0x10}}
	}
	add(1, "B", "B1", "x", 2, 1000)
	add(2, "A", "A1", "y", 1, 2000)
	add(5, "B", "B1", "w", 1, 3000)
	add(3, "a", "A2", "z", 0, 4000)
	add(4, "", "", "untagged", 0, 5000)
	files, err := Generate(db)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if _, err := ParseTable(b); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// albums by artist/album/trackno
	g, ids := treeOrder(t, files["01TREE01.DAT"])
	if fmt.Sprint(ids) != "[2 3 5 1 4]" {
		t.Errorf("01TREE01 order = %v", ids)
	}
	if fmt.Sprint(g) != "[[1 1 1] [2 1 2] [3 1 3] [4 1 5]]" {
		t.Errorf("01TREE01 groups = %v", g)
	}
	al := mustGroups(t, files["03GINF01.DAT"])
	if al[2][0].Text != "B1" || al[3][1].Text != UnknownArtist {
		t.Errorf("03GINF01 = %+v", al)
	}
	// artist -> album hierarchy: "A" and "a" are the same artist (case-insensitive)
	g, ids = treeOrder(t, files["01TREE2D.DAT"])
	if fmt.Sprint(ids) != "[2 3 5 1 4]" {
		t.Errorf("01TREE2D order = %v", ids)
	}
	want2D := "[[1 1 0] [2 1 0] [3 2 1] [4 2 2] [5 1 0] [6 2 3] [7 1 0] [8 2 5]]"
	if fmt.Sprint(g) != want2D {
		t.Errorf("01TREE2D groups = %v want %v", g, want2D)
	}
	// keys are real sums
	tbl, _ := ParseTable(files["03GINF02.DAT"])
	h, _ := decodeRecord(tbl.Class("GPFB").Elements[1]) // "B"
	if h.Key != 4000 {
		t.Errorf("artist B key = %d", h.Key)
	}
	// 04CNTINF has an empty slot per unused ID up to max
	db2, err := readFromFiles(t, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(db2.Tracks) != 5 || db2.Tracks[4].Title != "untagged" {
		t.Errorf("reread = %d tracks", len(db2.Tracks))
	}
}

func readFromFiles(t *testing.T, files map[string][]byte) (*DB, error) {
	dir := t.TempDir()
	if err := WriteDir(dir, files); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, tmpDir)); !os.IsNotExist(err) {
		t.Errorf("tmp dir left behind")
	}
	return Read(dir)
}

func TestTruncateUnits(t *testing.T) {
	s := strings.Repeat("あ", 60) + "😀" // 60 + 2 units
	if got := TruncateUnits(s, MaxTextUnits); got != strings.Repeat("あ", 60) {
		t.Errorf("surrogate pair split: %q", got)
	}
	long := strings.Repeat("x", 100)
	b := make([]byte, FrameSize)
	EncodeFrame(b, Frame{"TIT2", long})
	if f := DecodeFrame(b); len(f.Text) != MaxTextUnits {
		t.Errorf("len = %d", len(f.Text))
	}
}

func TestWriteDirKeepsCase(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "04cntinf.dat"), []byte("old"), 0o644)
	if err := WriteDir(dir, map[string][]byte{FileCNTINF: []byte("new")}); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "04cntinf.dat" {
		t.Errorf("entries = %v", ents)
	}
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}
