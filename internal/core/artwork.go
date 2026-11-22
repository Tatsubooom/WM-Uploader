package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/artwork"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Cover art, as SonicStage writes it (spec §5):
//
//   - every OMA file carries the cover as a GEOB frame "OMG_FENCA1": a 200x200 baseline JPEG;
//   - an album group may also reference three thumbnails in \OMGAUDIO\20Pxx\:
//     PICP = "200200;20Pxx\1GiiiiP0.JPG"
//     PIC0 = "096096;20Pxx\1Giiii01.JPG|032032;20Pxx\1Giiii02.JPG"
//     ("1G" is the tree number 01 as written by SonicStage's path builder; xx = iiii & 0x1F).

// thumbSizes are the album thumbnail sizes and file suffixes.
var thumbSizes = []struct {
	size   int
	suffix string
}{{200, "P0"}, {96, "01"}, {32, "02"}}

const jpegQuality = 90

func (l *Library) rewriteTag(id int, edit func([]oma.Frame) []oma.Frame) error {
	p := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	f, err := oma.Parse(b)
	if err != nil {
		return err
	}
	nb, err := oma.ReplaceTag(b, edit(f.Frames))
	if err != nil {
		return err
	}
	return writeAtomic(p, nb)
}

// SetTrackCover embeds src (any JPEG/PNG/WebP) as the 200x200 OMG_FENCA1 cover of a track;
// nil removes the cover. The DB is not changed.
func (l *Library) SetTrackCover(id int, src []byte) error {
	if src != nil && !l.Profile.Covers {
		return ErrNoCovers
	}
	if _, ok := l.DB.Tracks[id]; !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	var jpg []byte
	if src != nil {
		var err error
		if jpg, err = artwork.PrepareFramed(src, oma.CoverSize, jpegQuality); err != nil {
			return err
		}
	}
	if l.stage != nil {
		l.stage.covers[id] = jpg
		return nil
	}
	return l.rewriteTag(id, func(fs []oma.Frame) []oma.Frame { return oma.WithCover(fs, jpg) })
}

// TrackCover returns the embedded cover JPEG of a track, or nil.
func (l *Library) TrackCover(id int) ([]byte, error) {
	if l.stage != nil {
		if jpg, ok := l.stage.covers[id]; ok {
			return jpg, nil
		}
	}
	f, err := readOMAHeader(filepath.Join(l.Dev.OMG(), omg.OMAPath(id)))
	if err != nil {
		return nil, err
	}
	for _, fr := range f.Frames {
		if oma.IsCover(fr) {
			return oma.GEOBData(fr.Body), nil
		}
	}
	return nil, nil
}

func thumbRel(id int, suffix string) string {
	// "JM" is how SonicStage spells tree 0x36 in thumbnail names ('G'+3, 'G'+6); the player only follows the path.
	return fmt.Sprintf(`20P%02X\JM%04X%s.JPG`, id&0x1F, id, suffix)
}

func (l *Library) devPath(rel string) string {
	return filepath.Join(l.Dev.OMG(), filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/")))
}

// freeThumbNumber returns a number n such that none of the 20Pxx\JMnnnn*.JPG files exist yet.
// Thumbnails are never overwritten or deleted while transferring: security software
// (Trend Micro Apex One) kills processes that rewrite or delete many pictures in a row.
func (l *Library) freeThumbNumber(start int) int {
	for n := start; n <= 0xFFFF; n++ {
		free := true
		for _, ts := range thumbSizes {
			if _, err := os.Stat(l.devPath(thumbRel(n, ts.suffix))); err == nil {
				free = false
				break
			}
		}
		if free {
			return n
		}
	}
	return start
}

// SetAlbumThumbs writes the three album thumbnails for the album of track id and sets
// PICP / PIC0 of its group. Existing files are left untouched (see freeThumbNumber).
// Call Commit afterwards.
func (l *Library) SetAlbumThumbs(id int, src []byte) error {
	if !l.Profile.Covers {
		return ErrNoCovers
	}
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	if l.DB.AlbumPics == nil {
		l.DB.AlbumPics = map[string]omg.GroupPics{}
	}
	if l.stage != nil {
		if _, err := artwork.Prepare(src, 8, jpegQuality); err != nil {
			return err // not a picture: fail now, not when the change is written
		}
		for other := range l.stage.thumbs {
			if ot := l.DB.Tracks[other]; ot == nil || ot.AlbumKey() == t.AlbumKey() {
				delete(l.stage.thumbs, other)
			}
		}
		l.stage.thumbs[id] = src
		l.DB.AlbumPics[t.AlbumKey()] = omg.GroupPics{PICP: pendingPic}
		return nil
	}
	n := l.freeThumbNumber(id)
	var vals []string
	for _, ts := range thumbSizes {
		jpg, err := artwork.PrepareFramed(src, ts.size, jpegQuality)
		if err != nil {
			return err
		}
		rel := thumbRel(n, ts.suffix)
		if err := writeAtomic(l.devPath(rel), jpg); err != nil {
			return err
		}
		vals = append(vals, fmt.Sprintf("%03d%03d;%s", ts.size, ts.size, rel))
	}
	l.DB.AlbumPics[t.AlbumKey()] = omg.GroupPics{PICP: vals[0], PIC0: vals[1] + "|" + vals[2]}
	return nil
}

// ClearAlbumThumbs unlinks the thumbnails of the album of track id (files are kept). Call Commit afterwards.
func (l *Library) ClearAlbumThumbs(id int) error {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	delete(l.DB.AlbumPics, t.AlbumKey())
	return nil
}

// UnusedThumbs lists picture files in 20Pxx folders that no album references.
func (l *Library) UnusedThumbs() []string {
	used := map[string]bool{}
	for _, p := range l.DB.AlbumPics {
		for _, v := range strings.Split(p.PICP+"|"+p.PIC0, "|") {
			if _, rel, ok := strings.Cut(v, ";"); ok {
				used[strings.ToUpper(filepath.Clean(l.devPath(rel)))] = true
			}
		}
	}
	var out []string
	dirs, _ := filepath.Glob(filepath.Join(l.Dev.OMG(), "20P??"))
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.JPG"))
		for _, f := range files {
			if !used[strings.ToUpper(filepath.Clean(f))] {
				out = append(out, f)
			}
		}
	}
	return out
}

// AlbumEdit rewrites a whole album in one go. Tracks are given in the new order; their track
// numbers become 1..n. Cover replaces the album cover (nil keeps it); ClearCover removes it.
type AlbumEdit struct {
	Tracks     []AlbumTrack
	Album      string
	Artist     string
	Cover      []byte
	ClearCover bool
}

// AlbumTrack is one track of an AlbumEdit.
type AlbumTrack struct {
	ID    int
	Title string
}

// EditAlbum applies an AlbumEdit (tags, order, cover). Call Commit afterwards.
func (l *Library) EditAlbum(e AlbumEdit) error {
	if len(e.Tracks) == 0 {
		return fmt.Errorf("曲がありません")
	}
	artist, err := l.NormalizeArtist(e.Artist)
	if err != nil {
		return err
	}
	if e.Cover != nil && !l.Profile.Covers {
		return ErrNoCovers
	}
	first, ok := l.DB.Tracks[e.Tracks[0].ID]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", e.Tracks[0].ID)
	}
	oldPics, hadPics := l.DB.AlbumPics[first.AlbumKey()]
	for i, tr := range e.Tracks {
		if _, ok := l.DB.Tracks[tr.ID]; !ok {
			return fmt.Errorf("曲ID %d はありません", tr.ID)
		}
		title, album, no := tr.Title, e.Album, i+1
		if strings.TrimSpace(title) == "" {
			title = l.DB.Tracks[tr.ID].Title
		}
		if err := l.SetTags(tr.ID, TagEdit{Title: &title, Artist: &artist, Album: &album, TrackNo: &no}); err != nil {
			return err
		}
		switch {
		case e.Cover != nil:
			err = l.SetTrackCover(tr.ID, e.Cover)
		case e.ClearCover:
			err = l.SetTrackCover(tr.ID, nil)
		}
		if err != nil {
			return err
		}
	}
	newKey := l.DB.Tracks[e.Tracks[0].ID].AlbumKey()
	switch {
	case e.Cover != nil:
		return l.SetAlbumThumbs(e.Tracks[0].ID, e.Cover)
	case e.ClearCover:
		delete(l.DB.AlbumPics, newKey)
	case hadPics:
		l.DB.AlbumPics[newKey] = oldPics // keep the thumbnails when the album is renamed
	}
	return nil
}

// albumTracks returns the tracks of an album ordered by track number (unnumbered last), then ID.
func (l *Library) albumTracks(key string) []*omg.Track {
	var ts []*omg.Track
	for _, t := range l.DB.SortedTracks() {
		if t.AlbumKey() == key {
			ts = append(ts, t)
		}
	}
	sort.SliceStable(ts, func(i, j int) bool {
		a, b := ts[i].TrackNo, ts[j].TrackNo
		if a == 0 {
			a = 1 << 30
		}
		if b == 0 {
			b = 1 << 30
		}
		return a < b
	})
	return ts
}

// fillAlbumThumbs gives every album without thumbnails the cover of its lowest-numbered track
// that has one (the album list on the player shows only album thumbnails).
func (l *Library) fillAlbumThumbs() error {
	done := map[string]bool{}
	for _, t := range l.DB.SortedTracks() {
		key := t.AlbumKey()
		if done[key] {
			continue
		}
		done[key] = true
		if _, ok := l.DB.AlbumPics[key]; ok {
			continue
		}
		for _, at := range l.albumTracks(key) {
			if c, err := l.TrackCover(at.ID); err == nil && c != nil {
				if err := l.SetAlbumThumbs(at.ID, c); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// MoveTracks moves tracks into the album of track target (same album name and artist), numbered
// after its last track. Call Commit afterwards.
func (l *Library) MoveTracks(ids []int, target int) error {
	tt, ok := l.DB.Tracks[target]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", target)
	}
	album, artist := tt.Album, tt.Artist
	next := 0
	for _, t := range l.albumTracks(tt.AlbumKey()) {
		next = max(next, t.TrackNo)
	}
	for _, id := range ids {
		if id == target {
			continue
		}
		t, ok := l.DB.Tracks[id]
		if !ok {
			return fmt.Errorf("曲ID %d はありません", id)
		}
		if t.AlbumKey() == tt.AlbumKey() {
			continue
		}
		next++
		no := next
		if err := l.SetTags(id, TagEdit{Album: &album, Artist: &artist, TrackNo: &no}); err != nil {
			return err
		}
	}
	return nil
}

// SetAlbumCover sets src as the cover of every track of the album of track id and as its album
// thumbnails. Call Commit afterwards.
func (l *Library) SetAlbumCover(id int, src []byte) error {
	if !l.Profile.Covers {
		return ErrNoCovers
	}
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	ts := l.albumTracks(t.AlbumKey())
	for _, at := range ts {
		if err := l.SetTrackCover(at.ID, src); err != nil {
			return err
		}
	}
	return l.SetAlbumThumbs(ts[0].ID, src)
}
