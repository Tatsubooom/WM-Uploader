package omg

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DB file names, in the case used on the device.
const (
	FileGTRLST = "00GTRLST.DAT"
	FileTREINF = "02TREINF.DAT"
	FileCNTINF = "04CNTINF.DAT"
	FileCIDLST = "05CIDLST.DAT"
)

// Tree numbers used by Generation 7 (spec §3.1).
var treeIDs = []int{0x01, 0x02, 0x03, 0x04, 0x22, 0x2D}

func treeFile(n int) string { return fmt.Sprintf("01TREE%02X.DAT", n) }
func ginfFile(n int) string { return fmt.Sprintf("03GINF%02X.DAT", n) }

// DBFiles lists every file Generate produces.
func DBFiles() []string {
	fs := []string{FileGTRLST, FileTREINF, FileCNTINF, FileCIDLST}
	for _, n := range treeIDs {
		fs = append(fs, treeFile(n), ginfFile(n))
	}
	sort.Strings(fs)
	return fs
}

const gplbClassLen = 0x4010 // fixed by the format
const maxGroups = (gplbClassLen - 0x10) / 8

// Generate builds every DB file from the model.
func Generate(db *DB) (map[string][]byte, error) {
	if isExtended(db) {
		return genExtended(db)
	}
	ts := db.SortedTracks()
	out := map[string][]byte{
		FileGTRLST: genGTRLST(db.SysbAux, playlistLevels(db)),
		FileCNTINF: genCNTINF(db),
		FileCIDLST: genCIDLST(db),
	}
	plTree, plGinf, plKey, err := genPlaylists(db)
	if err != nil {
		return nil, err
	}
	out[FileTREINF] = genTREINF(ts, plKey)
	out[treeFile(0x22)], out[ginfFile(0x22)] = plTree, plGinf
	for _, n := range treeIDs {
		if n == 0x22 {
			continue
		}
		tree, ginf, err := genTree(n, ts, db.AlbumPics)
		if err != nil {
			return nil, err
		}
		out[treeFile(n)] = tree
		out[ginfFile(n)] = ginf
	}
	return out, nil
}

// ---- 00GTRLST ----

// gtlbElement encodes one tree definition. nKeys may exceed len(keys): tree 01 declares
// one (empty) key.
func gtlbElement(tree, kind, nKeys int, keys []string, extra string) []byte {
	b := make([]byte, 0x50)
	be.PutUint16(b[0:], uint16(tree))
	be.PutUint16(b[2:], uint16(kind))
	be.PutUint16(b[16:], uint16(nKeys))
	for i, k := range keys {
		copy(b[20+4*i:], k)
	}
	copy(b[48:], extra)
	return b
}

func genGTRLST(sysbAux uint32, levels22 int) []byte {
	if sysbAux == 0 {
		sysbAux = DefaultSysbAux
	}
	sysb := Class{Magic: "SYSB", Size: 0x50, Aux1: sysbAux, Elements: [][]byte{make([]byte, 0x50)}, Length: 0x70}
	gtlb := Class{Magic: "GTLB", Size: 0x50, Aux1: 6, Aux2: 0x04000000}
	gtlb.Elements = append(gtlb.Elements,
		gtlbElement(0x01, 1, 1, nil, ""),
		gtlbElement(0x02, 3, 1, []string{"TPE1"}, ""),
		gtlbElement(0x03, 3, 1, []string{"TALB"}, ""),
		gtlbElement(0x04, 3, 1, []string{"TCON"}, ""),
		gtlbElement(0x22, 2, levels22, nil, ""),
		gtlbElement(0x2D, 3, 2, []string{"TPE1", "TALB"}, "TRNOTTCCTTCC"),
	)
	for i := 5; i <= 0x2C; i++ {
		if i == 0x22 {
			continue
		}
		gtlb.Elements = append(gtlb.Elements, gtlbElement(i, 0, 0, nil, ""))
	}
	t := Table{Magic: "GTLT", Classes: []Class{sysb, gtlb}}
	return t.Encode()
}

// ---- 02TREINF ----

func totalMs(ts []*Track) uint32 {
	var s uint32
	for _, t := range ts {
		s += t.LengthMs
	}
	return s
}

func genTREINF(ts []*Track, playlistKey uint32) []byte {
	const size = 0x90
	total := totalMs(ts)
	c := Class{Magic: "GTFB", Size: size, Length: 0x1F00}
	for i := 1; i <= 0x2D; i++ {
		switch {
		case i <= 4:
			c.Elements = append(c.Elements, encodeRecord(size, recordHeader{Key: total}, []Frame{{"TIT2", ""}}))
		case i == 0x22:
			c.Elements = append(c.Elements, encodeRecord(size, recordHeader{Key: playlistKey}, []Frame{{"TIT2", ""}}))
		case i == 0x2D:
			c.Elements = append(c.Elements, encodeRecord(size, recordHeader{Key: total}, []Frame{{"TIT2", "STD_TPE1"}}))
		default:
			c.Elements = append(c.Elements, make([]byte, size))
		}
	}
	t := Table{Magic: "GTIF", Classes: []Class{c}}
	return t.Encode()
}

// ---- 04CNTINF / 05CIDLST ----

const cnfbSize = 0x290

func cnfbElement(t *Track, tsopArtist bool) []byte {
	var h recordHeader
	frames := []Frame{{"TIT2", ""}, {"TPE1", ""}, {"TALB", ""}, {"TCON", ""}, {"TSOP", ""}}
	if t != nil {
		be.PutUint16(h.Pre[2:], t.Protect)
		copy(h.Pre[4:], t.Props[:])
		h.Key = t.LengthMs
		frames[0].Text, frames[1].Text, frames[2].Text, frames[3].Text = t.Title, t.Artist, t.Album, t.Genre
		if tsopArtist { // SonicStage writes the artist name when there is no reading
			frames[4].Text = t.Artist
		}
	}
	return encodeRecord(cnfbSize, h, frames)
}

func genCNTINF(db *DB) []byte {
	c := Class{Magic: "CNFB", Size: cnfbSize}
	for id := 1; id <= db.MaxID(); id++ {
		c.Elements = append(c.Elements, cnfbElement(db.Tracks[id], isExtended(db)))
	}
	t := Table{Magic: "CNIF", Classes: []Class{c}}
	return t.Encode()
}

func genCIDLST(db *DB) []byte {
	c := Class{Magic: "CILB", Size: 0x30}
	for id := 1; id <= db.MaxID(); id++ {
		e := make([]byte, 0x30)
		if t := db.Tracks[id]; t != nil {
			copy(e, t.ContentID[:])
		}
		c.Elements = append(c.Elements, e)
	}
	t := Table{Magic: "CIDL", Classes: []Class{c}}
	return t.Encode()
}

// ---- 01TREExx / 03GINFxx ----

type gplb struct {
	group, level, first int
}

func (g gplb) bytes() []byte {
	b := make([]byte, 8)
	be.PutUint16(b[0:], uint16(g.group))
	be.PutUint16(b[2:], uint16(g.level<<8))
	be.PutUint16(b[4:], uint16(g.first))
	return b
}

// tplbLength reproduces the class length used by existing DBs:
// n*2+0x10 rounded up to the next multiple of 0x10, always adding at least one byte of padding.
func tplbLength(n int) int {
	l := n*2 + 0x10
	return l + 0x10 - l%0x10
}

func encodeTree(groups []gplb, order []*Track, gplbLen int) []byte {
	g := Class{Magic: "GPLB", Size: 8, Aux1: uint32(len(groups)), Length: gplbLen}
	for _, e := range groups {
		g.Elements = append(g.Elements, e.bytes())
	}
	t := Class{Magic: "TPLB", Size: 2, Aux1: uint32(len(order)), Length: tplbLength(len(order))}
	if len(order) == 0 && gplbLen == 0x10 {
		t.Length = 0x10
	}
	for _, tr := range order {
		e := make([]byte, 2)
		be.PutUint16(e, uint16(tr.ID))
		t.Elements = append(t.Elements, e)
	}
	tbl := Table{Magic: "TREE", Classes: []Class{g, t}}
	return tbl.Encode()
}

func encodeGinf(size int, recs [][]byte) []byte {
	c := Class{Magic: "GPFB", Size: size, Elements: recs}
	t := Table{Magic: "GPIF", Classes: []Class{c}}
	return t.Encode()
}

// span is a run of consecutive tracks sharing a group key.
type span struct {
	key    string
	tracks []*Track
}

func groupBy(ts []*Track, key func(*Track) string) []span {
	var out []span
	for _, t := range ts {
		k := key(t)
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].key, k) {
			out[n-1].tracks = append(out[n-1].tracks, t)
			continue
		}
		out = append(out, span{key: k, tracks: []*Track{t}})
	}
	return out
}

func artistAlbumKey(t *Track) string { return t.artistName() + "\x00" + t.albumName() }

func genTree(n int, ts []*Track, pics map[string]GroupPics) (tree, ginf []byte, err error) {
	var (
		order  []*Track
		groups []gplb
		recs   [][]byte
		size   int
	)
	artist := (*Track).artistName
	album := (*Track).albumName
	genre := (*Track).genreName
	title := func(t *Track) string { return t.Title }

	simple := func(sorted []*Track, key func(*Track) string, rec func(span) []byte) {
		order = sorted
		pos := 1
		for i, s := range groupBy(sorted, key) {
			groups = append(groups, gplb{group: i + 1, level: 1, first: pos})
			recs = append(recs, rec(s))
			pos += len(s.tracks)
		}
	}

	switch n {
	case 0x01: // albums (artist/album), with artwork slots
		size = 0x310
		simple(sortTracks(ts, thenTitleID(thenTrackNo(byKeys(artist, album)))), artistAlbumKey, func(s span) []byte {
			t := s.tracks[0]
			p := pics[t.AlbumKey()]
			return encodeRecord(size, recordHeader{Key: totalMs(s.tracks)}, []Frame{
				{"TIT2", t.albumName()}, {"TPE1", t.artistName()}, {"TCON", t.genreName()},
				{"TSOP", ""}, {"PICP", p.PICP}, {"PIC0", p.PIC0},
			})
		})
	case 0x02: // artists
		size = 0x90
		simple(sortTracks(ts, thenTitleID(byKeys(artist))), (*Track).artistName, func(s span) []byte {
			return encodeRecord(size, recordHeader{Key: totalMs(s.tracks)}, []Frame{{"TIT2", s.key}})
		})
	case 0x03: // albums
		size = 0x90
		simple(sortTracks(ts, thenTitleID(thenTrackNo(byKeys(album)))), (*Track).albumName, func(s span) []byte {
			return encodeRecord(size, recordHeader{Key: totalMs(s.tracks)}, []Frame{{"TIT2", s.key}})
		})
	case 0x04: // genres
		size = 0x90
		simple(sortTracks(ts, thenTitleID(byKeys(genre, title))), (*Track).genreName, func(s span) []byte {
			return encodeRecord(size, recordHeader{Key: totalMs(s.tracks)}, []Frame{{"TIT2", s.key}})
		})
	case 0x22: // playlists
		tree, ginf, _, err := genPlaylists(&DB{})
		return tree, ginf, err
	case 0x2D: // artist -> album hierarchy
		size = 0x110
		order = sortTracks(ts, thenTitleID(thenTrackNo(byKeys(artist, album))))
		groups = append(groups, gplb{group: 1, level: 1})
		recs = append(recs, encodeRecord(size, recordHeader{}, []Frame{{"TIT2", ""}, {"XSOT", ""}}))
		pos := 1
		for _, a := range groupBy(order, (*Track).artistName) {
			groups = append(groups, gplb{group: len(groups) + 1, level: 1})
			recs = append(recs, encodeRecord(size, recordHeader{}, []Frame{{"TIT2", a.key}, {"XSOT", a.key}}))
			for _, al := range groupBy(a.tracks, (*Track).albumName) {
				groups = append(groups, gplb{group: len(groups) + 1, level: 2, first: pos})
				recs = append(recs, encodeRecord(size, recordHeader{Key: totalMs(al.tracks)}, []Frame{{"TIT2", al.key}, {"XSOT", al.key}}))
				pos += len(al.tracks)
			}
		}
	default:
		return nil, nil, fmt.Errorf("omg: unknown tree %#x", n)
	}
	if len(groups) > maxGroups {
		return nil, nil, fmt.Errorf("omg: tree %02X has %d groups (max %d)", n, len(groups), maxGroups)
	}
	return encodeTree(groups, order, gplbClassLen), encodeGinf(size, recs), nil
}

// ---- writing to disk ----

const tmpDir = ".wmu_tmp"

// WriteDir writes the generated DB into dir (the OMGAUDIO folder).
// Files are first written to dir/.wmu_tmp, read back and verified, then moved into place.
func WriteDir(dir string, files map[string][]byte) error {
	tmp := filepath.Join(dir, tmpDir)
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(tmp, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := writeSync(p, files[n]); err != nil {
			return err
		}
		got, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, files[n]) {
			return fmt.Errorf("omg: verify failed for %s", n)
		}
	}
	for _, n := range names {
		dst := existingPath(dir, n)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(tmp, filepath.FromSlash(n)), dst); err != nil {
			return fmt.Errorf("omg: replace %s: %w", n, err)
		}
	}
	return os.RemoveAll(tmp)
}

// existingName keeps the on-device case of an existing file (FAT is case-insensitive,
// but JSymphonic writes lower case names).
func existingName(dir, name string) string {
	ents, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range ents {
			if strings.EqualFold(e.Name(), name) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	return filepath.Join(dir, name)
}

func writeSync(p string, b []byte) error {
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// existingPath resolves a slash-separated relative path, keeping the on-device case of every component.
func existingPath(dir, rel string) string {
	p := dir
	for _, c := range strings.Split(rel, "/") {
		p = existingName(p, c)
	}
	return p
}
