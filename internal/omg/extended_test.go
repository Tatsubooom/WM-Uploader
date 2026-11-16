package omg

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func extendedDB() *DB {
	db := NewDB()
	db.Layout = LayoutExtended
	add := func(id int, artist, album, title, genre string, no, year int, ms uint32) {
		db.Tracks[id] = &Track{ID: id, Artist: artist, Album: album, Title: title, Genre: genre, TrackNo: no, Year: year,
			LengthMs: ms, Protect: ProtectNone, Props: [4]byte{3, 0x80, 0xDD, 0x10},
			ContentID: [24]byte{0, 0, 0, 0, 1, 0x0f, 0x50, 0, 0, 4, 0, 0, 0, byte(id), 0, 0x57, 0x9d, 0x91, 0x63, 0x1b, 0, 0, 0, byte(id)}}
	}
	add(1, "からまき", "ヤツメ穴", "ヤツメ穴", "Music", 1, 2023, 1000)
	add(2, "夏毛", "あさやけ", "あさやけもゆうやけもないんだ", "", 0, 0, 2000)
	add(3, "夏毛", "あさやけ", "2曲目", "", 2, 0, 3000)
	add(5, "Unknown", "", ".", "", 0, 2020, 4000)
	db.AlbumPics[AlbumKey("夏毛", "あさやけ")] = GroupPics{PICP: `200200;20P03\JM0003P0.JPG`, PIC0: `096096;20P03\JM000301.JPG|032032;20P03\JM000302.JPG`}
	return db
}

func groupsOf(t *testing.T, tree, ginf []byte) (g [][3]int, ids []int, recs [][]Frame, keys []uint32) {
	t.Helper()
	g, ids = treeOrder(t, tree)
	tb, err := ParseTable(ginf)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tb.Class("GPFB").Elements {
		h, f := decodeRecord(e)
		recs, keys = append(recs, f), append(keys, h.Key)
	}
	return
}

func TestExtendedLayout(t *testing.T) {
	db := extendedDB()
	files, err := Generate(db)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if _, err := ParseTable(b); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(files) != 4+2*len(extTrees)+2 {
		t.Errorf("files = %d", len(files))
	}
	// 00GTRLST: 0x36 elements, 21 declared, SonicStage's header word
	gt, _ := ParseTable(files[FileGTRLST])
	gtlb := gt.Class("GTLB")
	if len(gtlb.Elements) != 0x36 || gtlb.Aux1 != 21 || gtlb.Aux2 != 0x04070000 || len(files[FileGTRLST]) != 0xA0+0x10+0x36*0x50 {
		t.Errorf("GTLB: %d elems aux %#x %#x, size %#x", len(gtlb.Elements), gtlb.Aux1, gtlb.Aux2, len(files[FileGTRLST]))
	}
	e36 := gtlb.Elements[20]
	if be.Uint16(e36) != 0x36 || string(e36[20:28]) != "TPE1TALB" || string(e36[48:60]) != "TRNOTTCCTTCC" {
		t.Errorf("tree 36 element % x", e36[:64])
	}
	// 02TREINF names
	ti, _ := ParseTable(files[FileTREINF])
	if h, f := decodeRecord(ti.Class("GTFB").Elements[0x36-1]); f[0].Text != "STD_TPE1_THUMBNAIL" || h.Key != 10000 {
		t.Errorf("02TREINF 36 = %q key %d", f[0].Text, h.Key)
	}
	if _, f := decodeRecord(ti.Class("GTFB").Elements[0x10-1]); f[0].Text != "AR_BOKMK1_PL" {
		t.Errorf("02TREINF 10 = %q", f[0].Text)
	}
	// tree 36: empty first group, artist (level 1) -> album (level 2) with pictures
	g, ids, recs, keys := groupsOf(t, files["01TREE36.DAT"], files["03GINF36.DAT"])
	if g[0] != [3]int{1, 1, 0} || recs[0][0].Text != "" {
		t.Errorf("36 first group %v %q", g[0], recs[0][0].Text)
	}
	var picp string
	for i, r := range recs {
		if r[0].Text == "あさやけ" {
			picp = r[1].Text
			if g[i][1] != 2 || keys[i] != 5000 || r[3].Text != "あさやけ" {
				t.Errorf("album group %v key %d xsot %q", g[i], keys[i], r[3].Text)
			}
		}
	}
	if picp == "" || len(ids) != 4 {
		t.Errorf("PICP %q ids %v", picp, ids)
	}
	// tree 32 has all 74 initials, in order, even empty ones
	g, _, recs, _ = groupsOf(t, files["01TREE32.DAT"], files["03GINF32.DAT"])
	if len(g) != len(initials) || recs[0][0].Text != "ア" || recs[len(recs)-1][0].Text != "etc." {
		t.Errorf("tree 32: %d groups", len(g))
	}
	// 05CIDLST / A_WM carry the same content IDs
	cid, _ := ParseTable(files[FileCIDLST])
	info, _ := ParseTable(files[DirAWM+"/"+FileExInfo])
	meta, _ := ParseTable(files[DirAWM+"/"+FileExMeta])
	for id := 1; id <= 5; id++ {
		c := cid.Classes[0].Elements[id-1][:24]
		if !bytes.Equal(c, info.Classes[0].Elements[id-1][:24]) || !bytes.Equal(c, meta.Classes[0].Elements[id-1][:24]) {
			t.Errorf("content ID mismatch for #%d", id)
		}
	}
	if info.Classes[0].Elements[0][0x21] != 0xFF || info.Classes[0].Elements[3][0x21] != 0 {
		t.Errorf("EXCNTINF rating bytes")
	}
	if f := DecodeFrame(meta.Classes[0].Elements[0][0x20+2*FrameSize:]); f.ID != "TYER" || f.Text != "2023" {
		t.Errorf("EXCNTMTA TYER = %+v", f)
	}
	if string(files[DirAWM+"/"+FileExInfo][4:8]) != "\x01\x00\x00\x00" {
		t.Errorf("A_WM version bytes")
	}
	// 04CNTINF TSOP = artist
	cn, _ := ParseTable(files[FileCNTINF])
	if _, f := decodeRecord(cn.Classes[0].Elements[0]); f[4].ID != "TSOP" || f[4].Text != "からまき" {
		t.Errorf("TSOP = %+v", f[4])
	}
}

func TestExtendedRoundTripAndMountLog(t *testing.T) {
	dir := t.TempDir()
	db := extendedDB()
	files, err := Generate(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteDir(dir, files); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 9, 30, 15, 0, time.Local)
	if err := WriteMountLog(dir, now); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(dir, DirAWM, FileMountLog))
	if err != nil || len(log) != mountLogSize || string(log[:4]) != "AFML" || string(log[0x30:0x34]) != "DTBL" || string(log[0xC0:0xC4]) != "MLBL" {
		t.Fatalf("mount log: %v len %#x", err, len(log))
	}
	st, _ := os.Stat(filepath.Join(dir, "01TREE01.DAT"))
	want := BCDTime(st.ModTime())
	if !bytes.Equal(log[0x40:0x48], want[:]) || !bytes.Equal(log[0x48:0x50], want[:]) {
		t.Errorf("DTBL times % x, file % x", log[0x40:0x50], want)
	}
	if want != [8]byte{0x20, 0x26, 0x11, 0x17, 0x09, 0x30, 0x14, 0} { // rounded down to 2 s
		t.Errorf("BCD = % x", want)
	}
	for _, f := range []int{1, 3, 4} {
		e := log[0xD0+(f-1)*0x10:]
		if e[0] != 1 || !bytes.Equal(e[8:16], want[:]) {
			t.Errorf("MLBL %d = % x", f, e[:16])
		}
	}
	if e := log[0xD0+4*0x10:]; e[0] != 0 {
		t.Errorf("MLBL 5 should be left to the player")
	}
	chg, err := os.ReadFile(filepath.Join(dir, FileTreeChgLog))
	if err != nil {
		t.Fatal(err)
	}
	ct, _ := ParseTable(chg)
	if ct.Magic != "GTCL" || len(ct.Class("BFCL").Elements) != 4 || be.Uint16(ct.Class("BFCL").Elements[3]) != 0x36 {
		t.Errorf("07GTCHLG = %+v", ct)
	}

	// read back: detected as extended, content IDs and player trees kept, regeneration is identical
	db2, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if db2.Layout != LayoutExtended || len(db2.Kept) != len(keptTreeIDs) || db2.Tracks[3].ContentID != db.Tracks[3].ContentID {
		t.Fatalf("reread: layout %v kept %d", db2.Layout, len(db2.Kept))
	}
	for id, tr := range db.Tracks { // TrackNo/Year come from the OMA files, not the DB
		db2.Tracks[id].TrackNo, db2.Tracks[id].Year = tr.TrackNo, tr.Year
	}
	files2, err := Generate(db2)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if !bytes.Equal(files2[name], b) {
			t.Errorf("%s changed on rewrite (at %#x)", name, firstDiff(files2[name], b))
		}
	}
	// a player-filled bookmark that references a deleted track is reset
	delete(db2.Tracks, 5)
	if _, _, ok := keptTree(db2, 0x10); !ok {
		t.Errorf("empty bookmark tree should be kept")
	}
}

func TestInitialOf(t *testing.T) {
	cases := map[string]string{"からまき": "カ", "ヤツメ穴": "ヤ", "ぁ": "ア", "ッ": "ツ", "がぎ": "カ", "ﾊﾟ": "ハ", "abc": "A",
		"ＺＥＮ": "Z", "9mm": "0-9", "全て": "etc.", "": "etc.", ".": "etc.", "Éclair": "E"}
	for in, want := range cases {
		if got := initialOf(in); got != want {
			t.Errorf("initialOf(%q) = %q, want %q", in, got, want)
		}
	}
}
