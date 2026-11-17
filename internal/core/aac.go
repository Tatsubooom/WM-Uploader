package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Experimental AAC wrapping (device test T6). The payload layout SonicStage uses for AAC in OMA
// is unknown, so several candidates are written and checked on the player:
//
//	1: ADTS stream, audio copied (no re-encoding)
//	2: the content of the MP4 'mdat' boxes (what JSymphonic copies)
//	3: the whole MP4 file
//	4: ADTS stream re-encoded to AAC-LC 320 kbps
const aacVariants = 4

var aacSRIndex = map[int]byte{96000: 0, 88200: 1, 64000: 2, 48000: 3, 44100: 4, 32000: 5, 24000: 6,
	22050: 7, 16000: 8, 12000: 9, 11025: 0xA, 8000: 0xB}

// aacProps follows JSymphonic: codec 2, u16 (0x5000 + kbps), channels << 4 | sampling-rate index.
func aacProps(kbps, channels, rate int) [4]byte {
	var p [4]byte
	p[0] = oma.CodecAAC
	binary.BigEndian.PutUint16(p[1:], uint16(0x5000+kbps))
	p[3] = byte(channels)<<4 | aacSRIndex[rate]
	return p
}

func runFFmpeg(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// mdatPayload concatenates the payloads of the top-level 'mdat' boxes of an MP4 file.
func mdatPayload(b []byte) ([]byte, error) {
	var out []byte
	for p := 0; p+8 <= len(b); {
		size := int(binary.BigEndian.Uint32(b[p:]))
		typ := string(b[p+4 : p+8])
		hdr := 8
		if size == 1 && p+16 <= len(b) {
			size = int(binary.BigEndian.Uint64(b[p+8:]))
			hdr = 16
		} else if size == 0 {
			size = len(b) - p
		}
		if size < hdr || p+size > len(b) {
			break
		}
		if typ == "mdat" {
			out = append(out, b[p+hdr:p+size]...)
		}
		p += size
	}
	if len(out) == 0 {
		return nil, errors.New("mdat not found")
	}
	return out, nil
}

// countADTS returns the number of ADTS frames.
func countADTS(b []byte) int {
	n := 0
	for p := 0; p+7 <= len(b); {
		if b[p] != 0xFF || b[p+1]&0xF6 != 0xF0 {
			break
		}
		l := int(b[p+3]&0x03)<<11 | int(b[p+4])<<3 | int(b[p+5])>>5
		if l < 7 {
			break
		}
		n++
		p += l
	}
	return n
}

func (l *Library) addAAC(ctx context.Context, it AddItem, in *media.Info, opt AddOptions) (r AddResult) {
	r.Src = it.Src
	v := opt.AACVariant
	if v < 1 || v > aacVariants {
		r.Err = fmt.Errorf("unknown AAC variant %d", v)
		return
	}
	if in.Codec != "aac" && v != 4 {
		r.Err = fmt.Errorf("AAC ではありません (%s)", in.Codec)
		return
	}
	tmp, err := os.MkdirTemp(opt.TempDir, "wmu-aac-*")
	if err != nil {
		r.Err = err
		return
	}
	defer os.RemoveAll(tmp)

	kbps := in.BitRate / 1000
	var audio []byte
	switch v {
	case 1, 4:
		dst := filepath.Join(tmp, "a.aac")
		args := []string{"-i", it.Src, "-vn", "-map", "0:a:0", "-map_metadata", "-1"}
		if v == 1 {
			args = append(args, "-c:a", "copy")
		} else {
			args = append(args, "-ar", "44100", "-ac", "2", "-c:a", "aac", "-b:a", "320k")
			kbps = 320
		}
		if err := runFFmpeg(ctx, append(args, "-f", "adts", dst)...); err != nil {
			r.Err = err
			return
		}
		audio, err = os.ReadFile(dst)
	case 2:
		var raw []byte
		if raw, err = os.ReadFile(it.Src); err == nil {
			audio, err = mdatPayload(raw)
		}
	case 3:
		audio, err = os.ReadFile(it.Src)
	}
	if err != nil {
		r.Err = err
		return
	}
	rate := in.SampleRate
	if v == 4 {
		rate = 44100
	}
	lengthMs := uint32(in.Duration * 1000)
	frames := uint32((uint64(lengthMs)*uint64(rate)/1000 + 1023) / 1024)
	if n := countADTS(audio); n > 0 {
		frames = uint32(n)
	}
	var spec [12]byte
	binary.BigEndian.PutUint32(spec[0:], lengthMs)
	binary.BigEndian.PutUint32(spec[4:], frames)
	props := aacProps(kbps, 2, rate)
	r.Converted = v == 4
	r.Stream = fmt.Sprintf("AAC variant %d: %dHz %dkbps %d frames %dms, payload %d bytes", v, rate, kbps, frames, lengthMs, len(audio))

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
	if err := writeAtomic(filepath.Join(l.Dev.OMG(), omg.OMAPath(id)), oma.Wrap(meta, props, spec, lengthMs, audio)); err != nil {
		r.Err = err
		return
	}
	l.DB.Tracks[id] = &omg.Track{
		ID: id, Title: meta.Title, Artist: meta.Artist, Album: meta.Album, Genre: meta.Genre,
		TrackNo: meta.TrackNo, LengthMs: lengthMs, Protect: omg.ProtectNone, Props: props,
		Year: meta.Year, ContentID: meta.ContentID,
	}
	return
}
