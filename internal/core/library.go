// Package core implements the use cases shared by the CLI and (later) the UI:
// listing, adding and removing tracks on a Walkman.
package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Library is an opened Walkman database.
type Library struct {
	Dev *device.Device
	DB  *omg.DB
}

// Open reads the DB and fills track numbers from the OMA headers.
func Open(d *device.Device) (*Library, error) {
	db, err := omg.Read(d.OMG())
	if err != nil {
		return nil, err
	}
	for _, t := range db.Tracks {
		if f, err := readOMAHeader(filepath.Join(d.OMG(), omg.OMAPath(t.ID))); err == nil {
			t.TrackNo = f.TrackNo()
		}
	}
	return &Library{Dev: d, DB: db}, nil
}

func readOMAHeader(p string) (*oma.File, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var h [10]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return nil, err
	}
	s := h[6:10]
	tagLen := 10 + (int(s[0]&0x7F)<<21 | int(s[1]&0x7F)<<14 | int(s[2]&0x7F)<<7 | int(s[3]&0x7F))
	buf := make([]byte, tagLen+0x60)
	copy(buf, h[:])
	n, err := io.ReadFull(f, buf[10:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return oma.Parse(buf[:10+n])
}

// Commit writes the DB files. Call after all OMA files have been written.
func (l *Library) Commit() error {
	files, err := omg.Generate(l.DB)
	if err != nil {
		return err
	}
	return omg.WriteDir(l.Dev.OMG(), files)
}

// AddOptions controls conversion.
type AddOptions struct {
	TranscodeKbps int    // bitrate used when conversion is needed (default 320)
	TempDir       string // for ffmpeg output
	Artist        string // artist for every added file; "" means Unknown. The file's own tag is not used.
	DryRun        bool
}

// AddResult describes what happened to one input file.
type AddResult struct {
	Src       string
	ID        int
	Title     string
	Converted bool
	Reason    string // why it was converted
	Stream    string
	Err       error
}

// Plan decides whether src can be wrapped as-is.
// The NW-S706F plays MP3 correctly only at 44.1 kHz (spec §4.2), and AAC/LPCM are not implemented yet.
func Plan(in *media.Info) (convert bool, reason string) {
	switch {
	case in.Codec != "mp3":
		return true, fmt.Sprintf("%s は未対応のため MP3 に変換", in.Codec)
	case in.SampleRate != 44100:
		return true, fmt.Sprintf("%dHz のため 44.1kHz に変換", in.SampleRate)
	}
	return false, ""
}

// Add transfers files to the device and updates the model (call Commit afterwards).
func (l *Library) Add(ctx context.Context, srcs []string, opt AddOptions, progress func(AddResult)) []AddResult {
	if opt.TranscodeKbps == 0 {
		opt.TranscodeKbps = 320
	}
	artist, err := NormalizeArtist(opt.Artist)
	if err != nil {
		var rs []AddResult
		for _, s := range srcs {
			r := AddResult{Src: s, Err: err}
			rs = append(rs, r)
			if progress != nil {
				progress(r)
			}
		}
		return rs
	}
	opt.Artist = artist
	var results []AddResult
	for _, src := range srcs {
		r := l.addOne(ctx, src, opt)
		results = append(results, r)
		if progress != nil {
			progress(r)
		}
	}
	return results
}

func (l *Library) addOne(ctx context.Context, src string, opt AddOptions) (r AddResult) {
	r.Src = src
	in, err := media.Probe(ctx, src)
	if err != nil {
		r.Err = err
		return
	}
	audioPath := src
	if r.Converted, r.Reason = Plan(in); r.Converted {
		tmp, err := os.CreateTemp(opt.TempDir, "wmu-*.mp3")
		if err != nil {
			r.Err = err
			return
		}
		tmp.Close()
		defer os.Remove(tmp.Name())
		if err := media.TranscodeMP3(ctx, src, tmp.Name(), opt.TranscodeKbps, in.Channels); err != nil {
			r.Err = err
			return
		}
		audioPath = tmp.Name()
	}
	raw, err := os.ReadFile(audioPath)
	if err != nil {
		r.Err = err
		return
	}
	mp3, err := oma.ScanMP3(raw)
	if err != nil {
		r.Err = err
		return
	}
	if mp3.SampleRate != 44100 || mp3.VersionBits != 3 {
		r.Err = fmt.Errorf("変換後も 44.1kHz MPEG1 になっていません: %s", mp3)
		return
	}
	r.Stream = mp3.String()

	meta := oma.Meta{
		Title:       in.Tag("title"),
		Artist:      opt.Artist,
		Album:       in.Tag("album"),
		Genre:       in.Tag("genre"),
		TrackNo:     in.TrackNo(),
		Year:        in.Year(),
		Transferred: time.Now(),
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	}
	meta.Title = omg.TruncateUnits(meta.Title, omg.MaxTextUnits)
	r.Title = meta.Title

	id, err := l.DB.FreeID()
	if err != nil {
		r.Err = err
		return
	}
	r.ID = id
	if opt.DryRun {
		l.DB.Tracks[id] = &omg.Track{ID: id} // reserve the ID for the rest of the dry run
		return
	}
	data := oma.WrapMP3(meta, mp3)
	dst := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
	if err := writeAtomic(dst, data); err != nil {
		r.Err = err
		return
	}
	l.DB.Tracks[id] = &omg.Track{
		ID: id, Title: meta.Title, Artist: meta.Artist, Album: meta.Album, Genre: meta.Genre,
		TrackNo: meta.TrackNo, LengthMs: mp3.LengthMs, Protect: omg.ProtectNone, Props: mp3.Props(),
	}
	return
}

func writeAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".wmu"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// RollbackOMA deletes OMA files written by Add whose DB update failed.
func (l *Library) RollbackOMA(results []AddResult) {
	for _, r := range results {
		if r.Err == nil && r.ID != 0 {
			os.Remove(filepath.Join(l.Dev.OMG(), omg.OMAPath(r.ID)))
			delete(l.DB.Tracks, r.ID)
		}
	}
}

// Remove deletes tracks: the DB is rewritten first, then the OMA files are deleted,
// so an interruption never leaves the DB pointing at missing files.
func (l *Library) Remove(ids []int) error {
	for _, id := range ids {
		if _, ok := l.DB.Tracks[id]; !ok {
			return fmt.Errorf("曲ID %d はありません", id)
		}
	}
	for _, id := range ids {
		delete(l.DB.Tracks, id)
	}
	if err := l.Commit(); err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		p := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SetArtwork embeds (or with nil removes) a cover JPEG in the OMA file of a track
// (artwork method A: GEOB "OMG_FTHBL" in the ea3 tag). The DB is not changed.
func (l *Library) SetArtwork(id int, jpeg []byte) error {
	if _, ok := l.DB.Tracks[id]; !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	p := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	f, err := oma.Parse(b)
	if err != nil {
		return err
	}
	nb, err := oma.ReplaceTag(b, oma.WithThumbnail(f.Frames, jpeg))
	if err != nil {
		return err
	}
	return writeAtomic(p, nb)
}

// Artwork returns the embedded cover JPEG of a track, or nil.
func (l *Library) Artwork(id int) ([]byte, error) {
	f, err := readOMAHeader(filepath.Join(l.Dev.OMG(), omg.OMAPath(id)))
	if err != nil {
		return nil, err
	}
	for _, fr := range f.Frames {
		if oma.IsThumbnail(fr) {
			return oma.GEOBData(fr.Body), nil
		}
	}
	return nil, nil
}

// TagEdit holds the fields to change; nil fields are left as they are.
type TagEdit struct {
	Title, Artist, Album, Genre *string
}

// SetTags updates a track's text fields in both the OMA ea3 tag and the model.
// Call Commit afterwards to rewrite the DB.
func (l *Library) SetTags(id int, e TagEdit) error {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	if e.Artist != nil {
		a, err := NormalizeArtist(*e.Artist)
		if err != nil {
			return err
		}
		e.Artist = &a
	}
	p := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	f, err := oma.Parse(b)
	if err != nil {
		return err
	}
	set := map[string]*string{"TIT2": e.Title, "TPE1": e.Artist, "TALB": e.Album, "TCON": e.Genre}
	frames := make([]oma.Frame, 0, len(f.Frames)+4)
	seen := map[string]bool{}
	for _, fr := range f.Frames {
		if v, ok := set[fr.ID]; ok && v != nil {
			frames = append(frames, oma.TextFrame(fr.ID, *v))
			seen[fr.ID] = true
			continue
		}
		frames = append(frames, fr)
	}
	for _, id := range []string{"TIT2", "TPE1", "TALB", "TCON"} {
		if v := set[id]; v != nil && !seen[id] {
			frames = append(frames, oma.TextFrame(id, *v))
		}
	}
	nb, err := oma.ReplaceTag(b, frames)
	if err != nil {
		return err
	}
	if err := writeAtomic(p, nb); err != nil {
		return err
	}
	trunc := func(s string) string { return omg.TruncateUnits(s, omg.MaxTextUnits) }
	if e.Title != nil {
		t.Title = trunc(*e.Title)
	}
	if e.Artist != nil {
		t.Artist = trunc(*e.Artist)
	}
	if e.Album != nil {
		t.Album = trunc(*e.Album)
	}
	if e.Genre != nil {
		t.Genre = trunc(*e.Genre)
	}
	return nil
}

// PicField selects which 03GINF01 frame(s) receive the picture reference (method B).
type PicField int

const (
	PicBoth PicField = iota
	PicPIC0
	PicPICP
)

// SetAlbumArtB stores a cover for the album of track id using artwork method B (spec §5.2):
// the JPEG is written to \OMGAUDIO\20Pcc\1GssssP0.JPG and the album group record gets
// "WWWHHH;20Pcc\1GssssP0.JPG" in PIC0 / PICP. Call Commit afterwards.
func (l *Library) SetAlbumArtB(id int, jpeg []byte, w, h int, field PicField) (string, error) {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return "", fmt.Errorf("曲ID %d はありません", id)
	}
	if w > 999 || h > 999 {
		return "", fmt.Errorf("画像は 999x999 以下にしてください")
	}
	rel := fmt.Sprintf(`20P%02X\1G%04XP0.JPG`, id&0x1F, id)
	if err := writeAtomic(filepath.Join(l.Dev.OMG(), filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/"))), jpeg); err != nil {
		return "", err
	}
	val := fmt.Sprintf("%03d%03d;%s", w, h, rel)
	p := omg.GroupPics{}
	switch field {
	case PicBoth:
		p.PIC0, p.PICP = val, val
	case PicPIC0:
		p.PIC0 = val
	case PicPICP:
		p.PICP = val
	}
	if l.DB.AlbumPics == nil {
		l.DB.AlbumPics = map[string]omg.GroupPics{}
	}
	l.DB.AlbumPics[t.AlbumKey()] = p
	return val, nil
}
