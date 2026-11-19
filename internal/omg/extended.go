package omg

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// The extended layout is what SonicStage 4.3 writes for the 2006-2007 players (NW-A80x; the
// NW-S70x/S71x of the same generation have the same trees). Facts taken from the public notes of
// a JSymphonic fork that made an NW-A808 work (see docs/spec §9); the code here is our own.

// extTree is one declared tree: ID, type and number of levels (00GTRLST order = SonicStage's).
type extTree struct{ id, kind, levels int }

var extTrees = []extTree{
	{0x01, 1, 1}, {0x02, 3, 1}, {0x03, 3, 1}, {0x04, 3, 1},
	{0x10, 2, 1}, {0x11, 2, 1}, {0x12, 2, 1}, {0x13, 2, 1}, {0x14, 2, 1}, {0x15, 2, 1},
	{0x22, 2, 0}, {0x2D, 2, 2}, {0x2E, 2, 1}, {0x2F, 4, 1},
	{0x30, 4, 3}, {0x31, 4, 2}, {0x32, 4, 1}, {0x33, 4, 3}, {0x34, 4, 2}, {0x35, 4, 2}, {0x36, 3, 2},
}

// keptTreeIDs are filled in by the player (or are SonicStage's playlists); they are preserved.
var keptTreeIDs = []int{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x2D, 0x2E, 0x35}

var extTreeNames = map[int]string{
	0x10: "AR_BOKMK1_PL", 0x11: "AR_BOKMK2_PL", 0x12: "AR_BOKMK3_PL", 0x13: "AR_BOKMK4_PL", 0x14: "AR_BOKMK5_PL",
	0x15: "AR_DELBOK_PL", 0x2D: "AR_HISTORY_PL", 0x2E: "AR_TOP100_PL", 0x2F: "AR_RATE_DB",
	0x30: "AR_TCON_DB_JPN", 0x31: "AR_TYER_DB_JPN", 0x32: "AR_ITRCK_DB_JPN", 0x33: "AR_ITPE1_DB_JPN",
	0x34: "AR_ITALB_DB_JPN", 0x35: "AR_LSTTRN_DB", 0x36: "STD_TPE1_THUMBNAIL",
}

// Files of the extended layout that live in A_WM.
const (
	DirAWM      = "A_WM"
	FileExInfo  = "EXCNTINF.DAT"
	FileExMeta  = "EXCNTMTA.DAT"
	exInfoSize  = 0x30
	exMetaSize  = 0x2A0
	contentHead = 0x20 // content ID (0x18) + 8 zeros at the start of A_WM elements
)

var awmVersion = [4]byte{1, 0, 0, 0}

func isExtended(db *DB) bool { return db.Layout == LayoutExtended }

// ---- 00GTRLST / 02TREINF ----

func genGTRLSTExtended(levels22 int) []byte {
	sysb := Class{Magic: "SYSB", Size: 0x50, Aux1: DefaultSysbAux, Elements: [][]byte{make([]byte, 0x50)}, Length: 0x70}
	gtlb := Class{Magic: "GTLB", Size: 0x50, Aux1: uint32(len(extTrees)), Aux2: 0x04070000}
	used := map[int]bool{}
	for _, t := range extTrees {
		used[t.id] = true
		switch t.id {
		case 0x02:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, t.levels, []string{"TPE1"}, ""))
		case 0x03:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, t.levels, []string{"TALB"}, ""))
		case 0x04:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, t.levels, []string{"TCON"}, ""))
		case 0x36:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, t.levels, []string{"TPE1", "TALB"}, "TRNOTTCCTTCC"))
		case 0x22:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, levels22, nil, ""))
		default:
			gtlb.Elements = append(gtlb.Elements, gtlbElement(t.id, t.kind, t.levels, nil, ""))
		}
	}
	for i := 1; i <= 0x36; i++ {
		if !used[i] {
			gtlb.Elements = append(gtlb.Elements, gtlbElement(i, 0, 0, nil, ""))
		}
	}
	t := Table{Magic: "GTLT", Classes: []Class{sysb, gtlb}}
	return t.Encode()
}

func genTREINFExtended(total uint32, keys map[int]uint32) []byte {
	const size = 0x90
	c := Class{Magic: "GTFB", Size: size, Length: 0x1F00}
	declared := map[int]bool{}
	for _, t := range extTrees {
		declared[t.id] = true
	}
	for i := 1; i <= 0x36; i++ {
		if !declared[i] {
			c.Elements = append(c.Elements, make([]byte, size))
			continue
		}
		key := total
		if k, ok := keys[i]; ok {
			key = k
		}
		c.Elements = append(c.Elements, encodeRecord(size, recordHeader{Key: key}, []Frame{{"TIT2", extTreeNames[i]}}))
	}
	t := Table{Magic: "GTIF", Classes: []Class{c}}
	return t.Encode()
}

// ---- generic level-based trees ----

type treeLevel struct {
	label   func(*Track) string
	sortKey func(*Track) string
	sortTag bool     // fill XSOT with the group name
	fixed   []string // if set, all these groups are written in this order, even when empty
}

type xgroup struct {
	level  int
	key    uint32
	tags   []string
	first  int
	tracks []*Track // set for groups of the last level
}

func sortByLevels(ts []*Track, levels []treeLevel) []*Track {
	out := append([]*Track(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, l := range levels {
			if c := strings.Compare(strings.ToLower(l.sortKey(a)), strings.ToLower(l.sortKey(b))); c != 0 {
				return c < 0
			}
			if c := strings.Compare(l.label(a), l.label(b)); c != 0 {
				return c < 0
			}
		}
		return thenTitleID(thenTrackNo(func(*Track, *Track) int { return 0 }))(a, b) < 0
	})
	return out
}

// buildLevels groups sorted tracks level by level (depth-first), like SonicStage's trees.
func buildLevels(groups *[]xgroup, order *[]*Track, ts []*Track, levels []treeLevel, depth int, tagNames []string) {
	l := levels[depth]
	last := depth == len(levels)-1
	var names []string
	var members [][]*Track
	if l.fixed != nil {
		for _, name := range l.fixed {
			var in []*Track
			for _, t := range ts {
				if l.label(t) == name {
					in = append(in, t)
				}
			}
			names = append(names, name)
			members = append(members, in)
		}
	} else {
		for _, t := range ts {
			n := l.label(t)
			if len(names) == 0 || names[len(names)-1] != n {
				names = append(names, n)
				members = append(members, nil)
			}
			members[len(members)-1] = append(members[len(members)-1], t)
		}
	}
	for i, name := range names {
		tags := make([]string, len(tagNames))
		for j, tn := range tagNames {
			if tn == "TIT2" || (tn == "XSOT" && l.sortTag) {
				tags[j] = name
			}
		}
		if !last {
			*groups = append(*groups, xgroup{level: depth + 1, tags: tags})
			buildLevels(groups, order, members[i], levels, depth+1, tagNames)
			continue
		}
		g := xgroup{level: depth + 1, tags: tags, tracks: members[i], key: totalMs(members[i])}
		if len(members[i]) > 0 {
			g.first = len(*order) + 1
		}
		*groups = append(*groups, g)
		*order = append(*order, members[i]...)
	}
}

func roundUp16(n int) int { return (n + 0xF) &^ 0xF }

func encodeXTree(tagNames []string, groups []xgroup, order []*Track) (tree, ginf []byte) {
	g := Class{Magic: "GPLB", Size: 8, Aux1: uint32(len(groups)), Length: max(0x4010, roundUp16(0x10+8*len(groups)))}
	for i, gr := range groups {
		g.Elements = append(g.Elements, gplb{group: i + 1, level: gr.level, first: gr.first}.bytes())
	}
	t := Class{Magic: "TPLB", Size: 2, Aux1: uint32(len(order)), Length: 0x10 + roundUp16(2*len(order))}
	for _, tr := range order {
		e := make([]byte, 2)
		be.PutUint16(e, uint16(tr.ID))
		t.Elements = append(t.Elements, e)
	}
	tbl := Table{Magic: "TREE", Classes: []Class{g, t}}
	size := 0x10 + len(tagNames)*FrameSize
	var recs [][]byte
	for _, gr := range groups {
		fr := make([]Frame, len(tagNames))
		for j, tn := range tagNames {
			fr[j] = Frame{tn, gr.tags[j]}
		}
		recs = append(recs, encodeRecord(size, recordHeader{Key: gr.key}, fr))
	}
	return tbl.Encode(), encodeGinf(size, recs)
}

// ---- initials (trees 32-34) ----

var initials = strings.Split("ア イ ウ エ オ カ キ ク ケ コ サ シ ス セ ソ タ チ ツ テ ト ナ ニ ヌ ネ ノ ハ ヒ フ ヘ ホ "+
	"マ ミ ム メ モ ヤ ユ ヨ ラ リ ル レ ロ ワ ヲ ン A B C D E F G H I J K L M N O P Q R S T U V W X Y Z 0-9 etc.", " ")

var smallKana = map[rune]rune{'ァ': 'ア', 'ィ': 'イ', 'ゥ': 'ウ', 'ェ': 'エ', 'ォ': 'オ', 'ッ': 'ツ', 'ャ': 'ヤ',
	'ュ': 'ユ', 'ョ': 'ヨ', 'ヮ': 'ワ', 'ヵ': 'カ', 'ヶ': 'ケ', 'ヰ': 'イ', 'ヱ': 'エ'}

// initialOf returns the browse initial of a name: a katakana, A-Z, "0-9" or "etc.".
// Names starting with kanji cannot be classified without a reading and go to "etc.".
func initialOf(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "etc."
	}
	first := []rune(name)[0]
	s := norm.NFKC.String(string(first))
	s = norm.NFD.String(s)
	r := []rune(strings.ToUpper(s))[0]
	if r >= 'ぁ' && r <= 'ゖ' {
		r += 'ァ' - 'ぁ'
	}
	if big, ok := smallKana[r]; ok {
		r = big
	}
	if r >= '0' && r <= '9' {
		return "0-9"
	}
	for _, in := range initials {
		if in == string(r) {
			return in
		}
	}
	return "etc."
}

// ---- the whole extended database ----

func singleGroupTree(name string) (tree, ginf []byte) {
	return encodeXTree([]string{"TIT2"}, []xgroup{{level: 1, tags: []string{name}}}, nil)
}

// keptTree returns the player's tree files when they only reference existing tracks.
func keptTree(db *DB, id int) (tree, ginf []byte, ok bool) {
	k, ok := db.Kept[id]
	if !ok {
		return nil, nil, false
	}
	t, err := ParseTable(k[0])
	if err != nil || t.Class("TPLB") == nil {
		return nil, nil, false
	}
	for _, e := range t.Class("TPLB").Elements {
		if _, exists := db.Tracks[int(be.Uint16(e))]; !exists {
			return nil, nil, false
		}
	}
	return k[0], k[1], true
}

// keyOfKeptTree is the sum of the keys of the groups holding titles (SonicStage's 02TREINF rule).
func keyOfKeptTree(tree, ginf []byte) uint32 {
	t, err1 := ParseTable(tree)
	g, err2 := ParseTable(ginf)
	if err1 != nil || err2 != nil || t.Class("GPLB") == nil || g.Class("GPFB") == nil {
		return 0
	}
	var sum uint32
	recs := g.Class("GPFB").Elements
	for _, e := range t.Class("GPLB").Elements {
		id, level, first := int(be.Uint16(e)), e[2], be.Uint16(e[4:])
		if level > 0 && first > 0 && id >= 1 && id <= len(recs) {
			sum += be.Uint32(recs[id-1][8:])
		}
	}
	return sum
}

func genExtended(db *DB) (map[string][]byte, error) {
	ts := db.SortedTracks()
	total := totalMs(ts)
	out := map[string][]byte{
		FileCNTINF: genCNTINF(db),
		FileCIDLST: genCIDLST(db),
	}
	put := func(id int, tree, ginf []byte) {
		out[treeFile(id)] = tree
		out[ginfFile(id)] = ginf
	}
	plTree, plGinf, plKey, err := genPlaylists(db)
	if err != nil {
		return nil, err
	}
	put(0x22, plTree, plGinf)
	keys := map[int]uint32{0x22: plKey}
	// base trees, same as the basic layout
	for _, id := range []int{0x01, 0x02, 0x03, 0x04} {
		tree, ginf, err := genTree(id, ts, db.AlbumPics)
		if err != nil {
			return nil, err
		}
		put(id, tree, ginf)
	}
	// player-owned trees
	defaults := map[int]string{0x10: "Bookmark 1", 0x11: "Bookmark 2", 0x12: "Bookmark 3", 0x13: "Bookmark 4",
		0x14: "Bookmark 5", 0x15: "Delete Bookmark", 0x2E: "TOP100"}
	for _, id := range keptTreeIDs {
		tree, ginf, ok := keptTree(db, id)
		if !ok {
			switch id {
			case 0x2D:
				tree, ginf = encodeXTree([]string{"TIT2"}, nil, nil)
			case 0x35:
				var gs []xgroup
				for _, n := range []string{"3rd Recent", "2nd Recent", "Most Recent"} {
					gs = append(gs, xgroup{level: 1, tags: []string{n, ""}})
				}
				tree, ginf = encodeXTree([]string{"TIT2", "XSOT"}, gs, nil)
			default:
				tree, ginf = singleGroupTree(defaults[id])
			}
		}
		put(id, tree, ginf)
		keys[id] = keyOfKeptTree(tree, ginf)
	}

	artist := treeLevel{label: (*Track).artistName, sortKey: (*Track).artistName, sortTag: true}
	album := treeLevel{label: (*Track).albumName, sortKey: (*Track).albumName, sortTag: true}
	genre := treeLevel{label: (*Track).genreName, sortKey: (*Track).genreName, sortTag: true}
	year := treeLevel{
		label: func(t *Track) string {
			if t.Year > 0 {
				return fmt.Sprint(t.Year)
			}
			return ""
		},
		sortKey: func(t *Track) string { // unknown first, then newest first
			if t.Year > 0 {
				return fmt.Sprintf("%05d", 99999-t.Year)
			}
			return ""
		},
		sortTag: true,
	}
	initial := func(f func(*Track) string) treeLevel {
		g := func(t *Track) string { return initialOf(f(t)) }
		return treeLevel{label: g, sortKey: g, fixed: initials}
	}
	titleSort := []string{"TIT2", "XSOT"}
	build := func(id int, levels []treeLevel, tags []string, lead []xgroup) []xgroup {
		groups := append([]xgroup(nil), lead...)
		var order []*Track
		buildLevels(&groups, &order, sortByLevels(ts, levels), levels, 0, tags)
		if len(groups) > maxGroups {
			return nil
		}
		tree, ginf := encodeXTree(tags, groups, order)
		put(id, tree, ginf)
		return groups
	}

	// 2F ratings: all tracks unrated for now (ratings live in EXCNTINF and are not yet surfaced)
	{
		names := []string{"☆☆☆☆☆", "☆☆☆☆", "☆☆☆", "☆☆", "☆", ""}
		var gs []xgroup
		order := sortByLevels(ts, []treeLevel{artist, album})
		for i, n := range names {
			g := xgroup{level: 1, tags: []string{n, ""}}
			if i == len(names)-1 && len(order) > 0 {
				g.first, g.key, g.tracks = 1, total, order
			}
			gs = append(gs, g)
		}
		tree, ginf := encodeXTree(titleSort, gs, order)
		put(0x2F, tree, ginf)
	}
	build(0x30, []treeLevel{genre, artist, album}, titleSort, nil)
	build(0x31, []treeLevel{year, artist}, titleSort, nil)
	build(0x32, []treeLevel{initial(func(t *Track) string { return t.Title })}, titleSort, nil)
	build(0x33, []treeLevel{initial((*Track).artistName), artist, album}, titleSort, nil)
	build(0x34, []treeLevel{initial((*Track).albumName), album}, titleSort, nil)

	// 36 artist -> album with thumbnails; the first group is empty as in SonicStage's databases
	{
		tags := []string{"TIT2", "PICP", "PIC0", "XSOT"}
		groups := []xgroup{{level: 1, tags: []string{"", "", "", ""}}}
		var order []*Track
		levels := []treeLevel{artist, album}
		buildLevels(&groups, &order, sortByLevels(ts, levels), levels, 0, tags)
		for i := range groups {
			if g := groups[i]; g.level == 2 && len(g.tracks) > 0 {
				p := db.AlbumPics[g.tracks[0].AlbumKey()]
				groups[i].tags[1], groups[i].tags[2] = p.PICP, p.PIC0
			}
		}
		if len(groups) > maxGroups {
			return nil, fmt.Errorf("omg: tree 36 has %d groups (max %d)", len(groups), maxGroups)
		}
		tree, ginf := encodeXTree(tags, groups, order)
		put(0x36, tree, ginf)
	}
	for _, id := range []int{0x30, 0x31, 0x32, 0x33, 0x34} {
		if out[treeFile(id)] == nil {
			return nil, fmt.Errorf("omg: tree %02X has too many groups", id)
		}
	}

	out[FileGTRLST] = genGTRLSTExtended(playlistLevels(db))
	out[FileTREINF] = genTREINFExtended(total, keys)
	info, meta := genAWM(db)
	out[DirAWM+"/"+FileExInfo] = info
	out[DirAWM+"/"+FileExMeta] = meta
	return out, nil
}

// ---- A_WM/EXCNTINF.DAT and EXCNTMTA.DAT ----

func awmTable(magic, class string, size int, elems [][]byte) []byte {
	v := awmVersion
	t := Table{Magic: magic, Version: &v, Classes: []Class{{Magic: class, Size: size, Elements: elems}}}
	return t.Encode()
}

func genAWM(db *DB) (info, meta []byte) {
	var infos, metas [][]byte
	for id := 1; id <= db.MaxID(); id++ {
		t := db.Tracks[id]
		ie, me := make([]byte, exInfoSize), make([]byte, exMetaSize)
		if t != nil {
			if old, ok := db.ExInfo[t.ContentID]; ok && t.ContentID != ([24]byte{}) && len(old) == exInfoSize {
				copy(ie, old)
			} else {
				copy(ie, t.ContentID[:])
				ie[contentHead] = 0      // rating 0..50
				ie[contentHead+1] = 0xFF // not set
			}
			if old, ok := db.ExMeta[t.ContentID]; ok && t.ContentID != ([24]byte{}) && len(old) == exMetaSize {
				copy(me, old)
			} else {
				copy(me, t.ContentID[:])
				yr, no := "", ""
				if t.Year > 0 {
					yr = fmt.Sprint(t.Year)
				}
				if t.TrackNo > 0 {
					no = fmt.Sprint(t.TrackNo)
				}
				for i, f := range []Frame{{"TSOT", t.Title}, {"TSOA", t.Album}, {"TYER", yr}, {"TRCK", no}, {"PCNT", "0"}} {
					EncodeFrame(me[contentHead+i*FrameSize:], f)
				}
			}
		}
		infos, metas = append(infos, ie), append(metas, me)
	}
	return awmTable("ARCI", "ARCB", exInfoSize, infos), awmTable("EXCM", "EXCB", exMetaSize, metas)
}
