package omg

import "fmt"

// Playlists live in tree 0x22 (01TREE22 / 03GINF22). Facts (spec §3.7):
//   - SonicStage's group class for tree 0x22 has the frames TIT2 TPE1 TCON TSOP PICP PIC0
//     (record size 0x310), the same as album groups (AuraPACAPI.dll, constructor 0x6d24d5fb,
//     registered with tree number 0x22).
//   - Each playlist is a level-1 group whose titles are a contiguous slice of TPLB in playlist
//     order; first index is 0 for an empty playlist; the key is the playlist's total length.
//   - 02TREINF's key for tree 0x22 is the sum of the keys of the groups holding titles.

const playlistRecSize = 0x310

// playlistLevels is the level count declared for tree 0x22 in 00GTRLST. SonicStage's database
// without playlists declares 0. With 0 and playlist groups present, the NW-S706F lists every group
// and title as a separate broken entry (2026-11-20), so like the bookmark trees (also type 2) we
// declare one level when there are playlists. [experiment, T8]
func playlistLevels(db *DB) int {
	if len(db.Playlists) > 0 {
		return 1
	}
	return 0
}

// Playlist is one user playlist. Tracks are track IDs in play order.
type Playlist struct {
	Name   string
	Tracks []int
	// PICP / PIC0 are kept from an existing database (SonicStage can attach a picture).
	PICP, PIC0 string
	// UID identifies the playlist while the app runs (positions change when playlists are
	// moved or deleted). Not stored on the device; 0 until core assigns one.
	UID int
}

// liveTracks returns the playlist's tracks that still exist, without duplicates.
func (p *Playlist) liveTracks(db *DB) []*Track {
	seen := map[int]bool{}
	var out []*Track
	for _, id := range p.Tracks {
		if t := db.Tracks[id]; t != nil && !seen[id] {
			seen[id] = true
			out = append(out, t)
		}
	}
	return out
}

// genPlaylists builds 01TREE22 / 03GINF22 and returns the 02TREINF key of the tree.
func genPlaylists(db *DB) (tree, ginf []byte, key uint32, err error) {
	if len(db.Playlists) == 0 {
		return encodeTree(nil, nil, 0x10), encodeGinf(playlistRecSize, nil), 0, nil
	}
	if len(db.Playlists) > maxGroups {
		return nil, nil, 0, fmt.Errorf("omg: %d playlists (max %d)", len(db.Playlists), maxGroups)
	}
	var (
		groups []gplb
		order  []*Track
		recs   [][]byte
	)
	for i, p := range db.Playlists {
		ts := p.liveTracks(db)
		g := gplb{group: i + 1, level: 1}
		if len(ts) > 0 {
			g.first = len(order) + 1
		}
		ms := totalMs(ts)
		if len(ts) > 0 {
			key += ms
		}
		groups = append(groups, g)
		order = append(order, ts...)
		recs = append(recs, encodeRecord(playlistRecSize, recordHeader{Key: ms}, []Frame{
			{"TIT2", p.Name}, {"TPE1", ""}, {"TCON", ""}, {"TSOP", ""}, {"PICP", p.PICP}, {"PIC0", p.PIC0},
		}))
	}
	return encodeTree(groups, order, gplbClassLen), encodeGinf(playlistRecSize, recs), key, nil
}

// readPlaylists loads tree 0x22. Track IDs that no longer exist are dropped; malformed files are ignored.
func readPlaylists(dir string, db *DB) {
	tb, err1 := ReadFile(dir, treeFile(0x22))
	gb, err2 := ReadFile(dir, ginfFile(0x22))
	if err1 != nil || err2 != nil {
		return
	}
	db.Playlists = parsePlaylists(tb, gb, db)
}

func parsePlaylists(tb, gb []byte, db *DB) []*Playlist {
	tt, err1 := ParseTable(tb)
	gt, err2 := ParseTable(gb)
	if err1 != nil || err2 != nil || tt.Class("GPLB") == nil || tt.Class("TPLB") == nil || gt.Class("GPFB") == nil {
		return nil
	}
	gpl, tpl, recs := tt.Class("GPLB").Elements, tt.Class("TPLB").Elements, gt.Class("GPFB").Elements
	type ent struct{ id, level, first int }
	var es []ent
	for _, e := range gpl {
		es = append(es, ent{int(be.Uint16(e)), int(e[2]), int(be.Uint16(e[4:]))})
	}
	var out []*Playlist
	for i, e := range es {
		if e.level == 0 || e.id < 1 || e.id > len(recs) {
			continue // unused / deleted group
		}
		p := &Playlist{}
		_, frames := decodeRecord(recs[e.id-1])
		for _, f := range frames {
			switch f.ID {
			case "TIT2":
				p.Name = f.Text
			case "PICP":
				p.PICP = f.Text
			case "PIC0":
				p.PIC0 = f.Text
			}
		}
		if e.first > 0 {
			end := len(tpl)
			for _, n := range es[i+1:] {
				if n.first > 0 {
					end = n.first - 1
					break
				}
			}
			for j := e.first - 1; j < end && j < len(tpl); j++ {
				if id := int(be.Uint16(tpl[j])); db.Tracks[id] != nil {
					p.Tracks = append(p.Tracks, id)
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// RemoveFromPlaylists drops the given track IDs from every playlist.
func (db *DB) RemoveFromPlaylists(ids ...int) {
	gone := map[int]bool{}
	for _, id := range ids {
		gone[id] = true
	}
	for _, p := range db.Playlists {
		kept := p.Tracks[:0]
		for _, id := range p.Tracks {
			if !gone[id] {
				kept = append(kept, id)
			}
		}
		p.Tracks = kept
	}
}
