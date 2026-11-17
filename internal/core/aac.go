package core

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
)

// AAC in OMA (device test T6, 2026-11-17): the payload is an ADTS stream. The MP4 container and
// the bare 'mdat' content are rejected by the NW-S706F (it skips to the end and freezes).

var aacSRIndex = map[int]byte{96000: 0, 88200: 1, 64000: 2, 48000: 3, 44100: 4, 32000: 5, 24000: 6,
	22050: 7, 16000: 8, 12000: 9, 11025: 0xA, 8000: 0xB}

// aacProps: codec 2, u16 (0x5000 + kbps), channels << 4 | sampling-rate index (as JSymphonic).
func aacProps(kbps, channels, rate int) [4]byte {
	var p [4]byte
	p[0] = oma.CodecAAC
	binary.BigEndian.PutUint16(p[1:], uint16(0x5000+kbps))
	p[3] = byte(channels)<<4 | aacSRIndex[rate]
	return p
}

// adtsInfo counts ADTS frames and reads the stream parameters from the first header.
func adtsInfo(b []byte) (frames, rate, channels int, ok bool) {
	rates := []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	for p := 0; p+7 <= len(b); {
		if b[p] != 0xFF || b[p+1]&0xF6 != 0xF0 {
			break
		}
		if frames == 0 {
			if idx := int(b[p+2]>>2) & 0xF; idx < len(rates) {
				rate = rates[idx]
			}
			channels = int(b[p+2]&1)<<2 | int(b[p+3]>>6)
		}
		l := int(b[p+3]&0x03)<<11 | int(b[p+4])<<3 | int(b[p+5])>>5
		if l < 7 {
			break
		}
		frames++
		p += l
	}
	return frames, rate, channels, frames > 0
}

// addAAC transfers src as AAC in OMA: copied as is (ModeAACCopy) or encoded to AAC-LC 320 kbps.
func (l *Library) addAAC(ctx context.Context, it AddItem, in *media.Info, opt AddOptions, plan PlanResult) (r AddResult) {
	r.Src = it.Src
	r.Converted, r.Reason = plan.Mode == ModeAACEncode, plan.Reason
	tmp, err := os.CreateTemp(opt.TempDir, "wmu-*.aac")
	if err != nil {
		r.Err = err
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if plan.Mode == ModeAACCopy {
		err = media.CopyADTS(ctx, it.Src, tmp.Name())
	} else {
		err = media.TranscodeAAC(ctx, it.Src, tmp.Name(), opt.AACKbps, in.Channels)
	}
	if err != nil {
		r.Err = err
		return
	}
	audio, err := os.ReadFile(tmp.Name())
	if err != nil {
		r.Err = err
		return
	}
	frames, rate, channels, ok := adtsInfo(audio)
	if !ok || rate != 44100 {
		r.Err = fmt.Errorf("AAC の変換結果が想定外です（%d Hz, %d frames）", rate, frames)
		return
	}
	lengthMs := uint32(uint64(frames) * 1024 * 1000 / uint64(rate))
	kbps := int(uint64(len(audio)) * 8 / max(uint64(lengthMs), 1))
	if plan.Mode == ModeAACEncode {
		kbps = opt.AACKbps
	}
	var spec [12]byte
	binary.BigEndian.PutUint32(spec[0:], lengthMs)
	binary.BigEndian.PutUint32(spec[4:], uint32(frames))
	props := aacProps(kbps, max(channels, 1), rate)
	r.Stream = fmt.Sprintf("AAC %dHz %dch %dkbps %d frames %dms", rate, channels, kbps, frames, lengthMs)
	return l.store(it, in, opt, r, props, spec, lengthMs, audio)
}

var _ = filepath.Join
