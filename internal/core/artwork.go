package core

import (
	"fmt"
	"os"
	"path/filepath"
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
	if _, ok := l.DB.Tracks[id]; !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	var jpg []byte
	if src != nil {
		var err error
		if jpg, err = artwork.Prepare(src, oma.CoverSize, jpegQuality); err != nil {
			return err
		}
	}
	return l.rewriteTag(id, func(fs []oma.Frame) []oma.Frame { return oma.WithCover(fs, jpg) })
}

// TrackCover returns the embedded cover JPEG of a track, or nil.
func (l *Library) TrackCover(id int) ([]byte, error) {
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
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	n := l.freeThumbNumber(id)
	var vals []string
	for _, ts := range thumbSizes {
		jpg, err := artwork.Prepare(src, ts.size, jpegQuality)
		if err != nil {
			return err
		}
		rel := thumbRel(n, ts.suffix)
		if err := writeAtomic(l.devPath(rel), jpg); err != nil {
			return err
		}
		vals = append(vals, fmt.Sprintf("%03d%03d;%s", ts.size, ts.size, rel))
	}
	if l.DB.AlbumPics == nil {
		l.DB.AlbumPics = map[string]omg.GroupPics{}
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
