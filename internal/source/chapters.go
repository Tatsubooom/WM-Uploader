package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
)

// Chapter is a chapter of a video (from info.json).
type Chapter struct {
	Start float64 `json:"start_time"`
	End   float64 `json:"end_time"`
	Title string  `json:"title"`
}

// Part is one chapter cut out of a download.
type Part struct {
	Path  string
	No    int // 1-based
	Title string
}

// chapterNoise strips numbering and timestamps that chapter titles often repeat: "01. ", "1) ", "[03:21] ", "#2 ".
var chapterNoise = regexp.MustCompile(`^\s*(\[?\d{1,2}:\d{2}(:\d{2})?\]?\s*[-–:]?\s*|#\d{1,3}[.)．、:：\-–]?\s+|\d{1,3}\s*[.)．、:：\-–]\s*)`)

// ChapterTitle cleans a chapter title for use as a track title.
func ChapterTitle(raw string) string {
	t := strings.TrimSpace(chapterNoise.ReplaceAllString(raw, ""))
	if t == "" {
		t = strings.TrimSpace(raw)
	}
	if t2, _ := splitTitle(t, ""); t2 != "" && strings.Contains(t, " - ") {
		t = t2 // "Artist - Title" inside a chapter title
	}
	return t
}

// SongChapters reports whether the chapters of a video look like separate songs (a medley, an
// album or a live set). YouTube also gives chapters to single songs: the timestamps of a lyrics
// list in the description become one chapter per line, and some videos have chapters for the
// parts of a song (intro, verse, chorus). Those are not split.
func (in *Info) SongChapters() bool {
	cs := in.Chapters
	if len(cs) < 2 {
		return false
	}
	total := in.Duration
	if last := cs[len(cs)-1].End; last > total {
		total = last
	}
	if total < 6*60 || total/float64(len(cs)) < 60 {
		return false
	}
	short := 0
	for _, c := range cs {
		if c.End > 0 && c.End-c.Start < 30 {
			short++
		}
	}
	return short*4 <= len(cs) // at most a quarter (an intro, an MC) is shorter than 30 s
}

// SplitChapters cuts d into one file per chapter (without re-encoding) in <id>_chapters next to it,
// with the thumbnail copied as cover.jpg so every part gets the cover. It returns nil when the
// chapters do not look like separate songs (SongChapters). Parts already cut are reused.
func SplitChapters(ctx context.Context, d *Download) ([]Part, error) {
	if d.Info == nil || !d.Info.SongChapters() {
		return nil, nil
	}
	base := strings.TrimSuffix(d.Audio, filepath.Ext(d.Audio))
	dir := base + "_chapters"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if d.Thumbnail != "" {
		if b, err := os.ReadFile(d.Thumbnail); err == nil {
			os.WriteFile(filepath.Join(dir, "cover.jpg"), b, 0o644)
		}
		if b, err := os.ReadFile(origPath(d.Thumbnail)); err == nil {
			os.WriteFile(filepath.Join(dir, "cover.orig.jpg"), b, 0o644)
		}
	}
	ext := filepath.Ext(d.Audio)
	var parts []Part
	for i, c := range d.Info.Chapters {
		p := Part{No: i + 1, Title: ChapterTitle(c.Title), Path: filepath.Join(dir, fmt.Sprintf("%02d%s", i+1, ext))}
		if p.Title == "" {
			p.Title = fmt.Sprintf("Track %02d", i+1)
		}
		end := c.End
		if i == len(d.Info.Chapters)-1 {
			end = 0 // to the end of the file
		}
		if st, err := os.Stat(p.Path); err != nil || st.Size() == 0 {
			tmp := p.Path + ".part" + ext
			if err := media.CutCopy(ctx, d.Audio, tmp, c.Start, end); err != nil {
				os.Remove(tmp)
				return nil, fmt.Errorf("チャプター %d の切り出し: %w", i+1, err)
			}
			if err := os.Rename(tmp, p.Path); err != nil {
				return nil, err
			}
		}
		parts = append(parts, p)
	}
	return parts, nil
}
