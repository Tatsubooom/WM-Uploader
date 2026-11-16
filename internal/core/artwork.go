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

// SetAlbumThumbs writes the three album thumbnails for the album of track id and sets
// PICP / PIC0 of its group. The thumbnails are named after the track ID (stable across rewrites).
// Call Commit afterwards.
func (l *Library) SetAlbumThumbs(id int, src []byte) error {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	l.removeAlbumThumbs(t.AlbumKey())
	var vals []string
	for _, ts := range thumbSizes {
		jpg, err := artwork.Prepare(src, ts.size, jpegQuality)
		if err != nil {
			return err
		}
		rel := thumbRel(id, ts.suffix)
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

// ClearAlbumThumbs removes the thumbnails of the album of track id. Call Commit afterwards.
func (l *Library) ClearAlbumThumbs(id int) error {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	l.removeAlbumThumbs(t.AlbumKey())
	return nil
}

func (l *Library) removeAlbumThumbs(key string) {
	p, ok := l.DB.AlbumPics[key]
	if !ok {
		return
	}
	for _, v := range strings.Split(p.PICP+"|"+p.PIC0, "|") {
		if _, rel, ok := strings.Cut(v, ";"); ok {
			os.Remove(l.devPath(rel))
		}
	}
	delete(l.DB.AlbumPics, key)
}
