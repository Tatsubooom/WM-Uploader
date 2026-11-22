package omg

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// ProtectNone is the protection value stored in 04CNTINF and the OMA EA3 header.
// This tool only writes unprotected files; it has no encryption or DRM support.
const ProtectNone uint16 = 0xFFFF

// MaxTrackID is the largest usable track ID (16-bit).
const MaxTrackID = 0xFFFF

// Track is one entry of 04CNTINF plus the fields needed to build the trees.
type Track struct {
	ID       int
	Title    string
	Artist   string
	Album    string
	Genre    string
	TrackNo  int // from the OMA ea3 tag (OMG_TRACK); not stored in 04CNTINF
	LengthMs uint32
	Protect  uint16
	Props    [4]byte // codec + params, see spec §4.2
	Year     int     // from the OMA ea3 tag (TYER); used by the extended trees
	// ContentID is the 24-byte content ID (OMA EA3 header +8, 05CIDLST, A_WM files). Zero if unknown.
	ContentID [24]byte
}

// DB is the in-memory model of an OMGAUDIO database.
type DB struct {
	Tracks map[int]*Track
	// SysbAux is the SYSB class header word of 00GTRLST.DAT. It is preserved from the
	// existing DB (JSymphonic writes 0xD1010100 because of a sign bug; Sony's value is
	// 0xD0000000). Zero means "use the default".
	SysbAux uint32
	// AlbumPics holds the PICP / PIC0 values of album groups (03GINF01), keyed by AlbumKey.
	AlbumPics map[string]GroupPics
	// Layout selects the basic (JSymphonic, 6 trees) or extended (SonicStage, 21 trees + A_WM) database.
	Layout Layout
	// Kept holds the raw files of trees filled in by the player (bookmarks, history, top 100,
	// recent transfers), read from an extended database so they survive a rewrite.
	Kept map[int][2][]byte
	// ExInfo / ExMeta hold existing A_WM elements by content ID (ratings, play counts written by the player).
	ExInfo, ExMeta map[[24]byte][]byte
	// Playlists are the user playlists (tree 0x22), in display order.
	Playlists []*Playlist
	// Reserved IDs are not handed out by FreeID (removed tracks whose OMA files are deleted only
	// after the DB has been written).
	Reserved map[int]bool
}

// Layout of the database.
type Layout int

const (
	// LayoutBasic is JSymphonic's 6-tree layout. Players accept it but start in "Simple Mode".
	LayoutBasic Layout = iota
	// LayoutExtended is SonicStage's layout for the 2006-2007 players (NW-S70x, NW-A80x): 21 trees,
	// A_WM files and a mount log. Needed for full mode and cover art.
	LayoutExtended
)

// GroupPics are the picture fields of an album group record in 03GINF01
// (artwork method B, spec §5.2). Values look like "240240;20P01\1G0001P0.JPG".
type GroupPics struct {
	PICP, PIC0 string
}

// AlbumKey identifies an album group (artist + album, case-insensitive), as used by tree 01.
func AlbumKey(artist, album string) string {
	return strings.ToLower(orUnknown(artist, UnknownArtist) + "\x00" + orUnknown(album, UnknownAlbum))
}

// AlbumKey returns the album group key of the track.
func (t *Track) AlbumKey() string { return AlbumKey(t.Artist, t.Album) }

// DefaultSysbAux is the SYSB header word written for a fresh database.
const DefaultSysbAux = 0xD0000000

// NewDB returns an empty database.
func NewDB() *DB {
	return &DB{Tracks: map[int]*Track{}, AlbumPics: map[string]GroupPics{}, Kept: map[int][2][]byte{},
		ExInfo: map[[24]byte][]byte{}, ExMeta: map[[24]byte][]byte{}}
}

// MaxID returns the largest track ID in use (0 if empty).
func (db *DB) MaxID() int {
	m := 0
	for id := range db.Tracks {
		if id > m {
			m = id
		}
	}
	return m
}

// FreeID returns the smallest unused track ID.
func (db *DB) FreeID() (int, error) {
	for id := 1; id <= MaxTrackID; id++ {
		if _, ok := db.Tracks[id]; !ok && !db.Reserved[id] {
			return id, nil
		}
	}
	return 0, fmt.Errorf("omg: no free track ID")
}

// SortedTracks returns the tracks ordered by ID.
func (db *DB) SortedTracks() []*Track {
	ts := make([]*Track, 0, len(db.Tracks))
	for _, t := range db.Tracks {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].ID < ts[j].ID })
	return ts
}

// OMAPath returns the path of the OMA file for a track ID, relative to OMGAUDIO.
func OMAPath(id int) string {
	return filepath.Join(fmt.Sprintf("10F%02X", id>>8), fmt.Sprintf("1%07X.OMA", id))
}

// Display names used for groups whose key is empty.
const (
	UnknownArtist = "Unknown"
	UnknownAlbum  = "Unknown Album"
	UnknownGenre  = "Unknown Genre"
)

func orUnknown(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (t *Track) artistName() string { return orUnknown(t.Artist, UnknownArtist) }
func (t *Track) albumName() string  { return orUnknown(t.Album, UnknownAlbum) }
func (t *Track) genreName() string  { return orUnknown(t.Genre, UnknownGenre) }

// collation key: case-insensitive, then exact as tie-breaker.
func less(a, b string) int {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		if la < lb {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

type cmpFn func(a, b *Track) int

func byKeys(keys ...func(*Track) string) cmpFn {
	return func(a, b *Track) int {
		for _, k := range keys {
			if c := less(k(a), k(b)); c != 0 {
				return c
			}
		}
		return 0
	}
}

func thenTrackNo(c cmpFn) cmpFn {
	return func(a, b *Track) int {
		if r := c(a, b); r != 0 {
			return r
		}
		if a.TrackNo != b.TrackNo {
			// tracks without a number go last
			an, bn := a.TrackNo, b.TrackNo
			if an == 0 {
				an = 1 << 30
			}
			if bn == 0 {
				bn = 1 << 30
			}
			if an < bn {
				return -1
			}
			return 1
		}
		return 0
	}
}

func thenTitleID(c cmpFn) cmpFn {
	return func(a, b *Track) int {
		if r := c(a, b); r != 0 {
			return r
		}
		if r := less(a.Title, b.Title); r != 0 {
			return r
		}
		return a.ID - b.ID
	}
}

func sortTracks(ts []*Track, c cmpFn) []*Track {
	out := append([]*Track(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool { return c(out[i], out[j]) < 0 })
	return out
}
