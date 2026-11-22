package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// AddItem is one file to transfer with its per-file settings (used by the GUI).
type AddItem struct {
	Src    string
	Artist string // validated with NormalizeArtist; "" = Unknown
	// Overrides; nil keeps the value from the file's tags.
	Title, Album, Genre *string
	TrackNo             *int
	// Cover is the picture to use (any JPEG/PNG/WebP). nil = no cover.
	Cover []byte
}

// AddItems transfers the items, embeds their covers and sets the album thumbnails
// (once per album, from the first item of the album that has a cover). Call Commit afterwards.
func (l *Library) AddItems(ctx context.Context, items []AddItem, opt AddOptions, progress func(i int, r AddResult)) []AddResult {
	if opt.TranscodeKbps == 0 {
		opt.TranscodeKbps = 320
	}
	results := make([]AddResult, len(items))
	albumCover := map[string]int{} // album key -> track ID whose cover is used
	covers := map[int][]byte{}
	hadPics := map[string]bool{}
	for k := range l.DB.AlbumPics {
		hadPics[k] = true
	}
	for i, it := range items {
		a, err := l.NormalizeArtist(it.Artist)
		if err != nil {
			results[i] = AddResult{Src: it.Src, Err: err}
		} else {
			it.Artist = a
			results[i] = l.addOne(ctx, it, opt)
			r := &results[i]
			if r.Err == nil && !opt.DryRun && it.Cover != nil && l.Profile.Covers {
				if err := l.SetTrackCover(r.ID, it.Cover); err != nil {
					r.Err = err
				} else {
					covers[r.ID] = it.Cover
					key := l.DB.Tracks[r.ID].AlbumKey()
					// an album already on the device keeps its thumbnails
					if _, done := albumCover[key]; !done && !hadPics[key] {
						albumCover[key] = r.ID
					}
				}
			}
		}
		if progress != nil {
			progress(i, results[i])
		}
	}
	for _, id := range albumCover {
		if err := l.SetAlbumThumbs(id, covers[id]); err != nil {
			for i := range results {
				if results[i].ID == id && results[i].Err == nil {
					results[i].Err = err
				}
			}
		}
	}
	return results
}

var coverNames = []string{"cover", "folder", "front", "albumart", "album"}
var imageExts = []string{".jpg", ".jpeg", ".png", ".webp"}

// FindCover looks for a cover for src: a picture embedded in the file, then a picture with the
// same base name (e.g. a yt-dlp thumbnail), then cover/folder/front.* in the same folder.
// It returns nil when nothing is found.
func FindCover(ctx context.Context, src string, in *media.Info) []byte {
	if in != nil && in.HasCover {
		if b, err := media.ExtractCover(ctx, src); err == nil && len(b) > 0 {
			return b
		}
	}
	base := strings.TrimSuffix(src, filepath.Ext(src))
	for _, ext := range imageExts {
		if b, err := os.ReadFile(base + ext); err == nil {
			return b
		}
	}
	dir := filepath.Dir(src)
	ents, _ := os.ReadDir(dir)
	for _, name := range coverNames {
		for _, e := range ents {
			n := strings.ToLower(e.Name())
			for _, ext := range imageExts {
				if n == name+ext {
					if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
						return b
					}
				}
			}
		}
	}
	return nil
}

// TrackInfo is a track as shown in the UI.
type TrackInfo struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Genre    string `json:"genre"`
	TrackNo  int    `json:"trackNo"`
	LengthMs uint32 `json:"lengthMs"`
	Codec    string `json:"codec"`
	HasCover bool   `json:"hasCover"`
}

// Tracks lists the tracks ordered by artist, album, track number.
func (l *Library) Tracks() []TrackInfo {
	var out []TrackInfo
	for _, t := range l.DB.SortedTracks() {
		codec := map[byte]string{0: "ATRAC3", 1: "ATRAC3+", 2: "AAC", 3: "MP3", 4: "LPCM", 5: "WMA"}[t.Props[0]]
		_, hasPics := l.DB.AlbumPics[t.AlbumKey()]
		out = append(out, TrackInfo{ID: t.ID, Title: t.Title, Artist: t.Artist, Album: t.Album, Genre: t.Genre,
			TrackNo: t.TrackNo, LengthMs: t.LengthMs, Codec: codec, HasCover: hasPics})
	}
	return out
}

var _ = omg.MaxTrackID
