package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// addPCM transfers a lossless source as 44.1 kHz / 16 bit / stereo linear PCM in an OMA file.
func (l *Library) addPCM(ctx context.Context, it AddItem, in *media.Info, opt AddOptions) (r AddResult) {
	r.Src = it.Src
	variant := max(opt.LPCMVariant, 1)
	v, ok := oma.LPCMVariants[variant]
	if !ok {
		r.Err = fmt.Errorf("unknown LPCM variant %d", opt.LPCMVariant)
		return
	}
	r.Converted = in.Codec != "pcm_s16le" || in.SampleRate != 44100 || in.Channels != 2
	r.Reason = fmt.Sprintf("ロスレス: %s %dHz → PCM 44.1kHz/16bit", in.Codec, in.SampleRate)
	tmp, err := os.CreateTemp(opt.TempDir, "wmu-*.pcm")
	if err != nil {
		r.Err = err
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := media.TranscodePCM(ctx, it.Src, tmp.Name(), v.BigEndian); err != nil {
		r.Err = err
		return
	}
	pcm, err := os.ReadFile(tmp.Name())
	if err != nil {
		r.Err = err
		return
	}
	pcm = pcm[:len(pcm)/4*4]
	spec, lengthMs := oma.LPCMSpec(len(pcm))
	r.Stream = fmt.Sprintf("LPCM 44100Hz 16bit stereo %dms (variant %d)", lengthMs, variant)

	meta := oma.Meta{
		Title: in.Tag("title"), Artist: it.Artist, Album: in.Tag("album"), Genre: in.Tag("genre"),
		TrackNo: in.TrackNo(), Year: in.Year(), Transferred: time.Now(), ContentID: oma.NewContentID(),
	}
	if it.Title != nil {
		meta.Title = *it.Title
	}
	if it.Album != nil {
		meta.Album = *it.Album
	}
	if it.Genre != nil {
		meta.Genre = *it.Genre
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSuffix(filepath.Base(it.Src), filepath.Ext(it.Src))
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
		l.DB.Tracks[id] = &omg.Track{ID: id}
		return
	}
	if err := writeAtomic(filepath.Join(l.Dev.OMG(), omg.OMAPath(id)), oma.Wrap(meta, v.Props, spec, lengthMs, pcm)); err != nil {
		r.Err = err
		return
	}
	l.DB.Tracks[id] = &omg.Track{
		ID: id, Title: meta.Title, Artist: meta.Artist, Album: meta.Album, Genre: meta.Genre,
		TrackNo: meta.TrackNo, LengthMs: lengthMs, Protect: omg.ProtectNone, Props: v.Props,
		Year: meta.Year, ContentID: meta.ContentID,
	}
	return
}
