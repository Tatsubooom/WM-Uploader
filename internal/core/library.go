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
	buf := make([]byte, 256*1024)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return oma.Parse(buf[:n])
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
		Artist:      in.Tag("artist", "album_artist", "albumartist"),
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
