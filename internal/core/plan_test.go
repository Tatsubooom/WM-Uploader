package core

import (
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
)

func TestPlan(t *testing.T) {
	cases := []struct {
		in   media.Info
		mp3  bool
		mode string
	}{
		{media.Info{Codec: "mp3", SampleRate: 44100}, false, ModeMP3Copy},
		{media.Info{Codec: "mp3", SampleRate: 48000}, false, ModeAACEncode},
		{media.Info{Codec: "aac", Profile: "LC", SampleRate: 44100, Channels: 2, BitRate: 128000}, false, ModeAACCopy},
		{media.Info{Codec: "aac", Profile: "LC", SampleRate: 48000, Channels: 2, BitRate: 128000}, false, ModeAACEncode},
		{media.Info{Codec: "aac", Profile: "HE-AAC", SampleRate: 44100, Channels: 2, BitRate: 64000}, false, ModeAACEncode},
		{media.Info{Codec: "opus", SampleRate: 48000, Channels: 2}, false, ModeAACEncode},
		{media.Info{Codec: "flac", SampleRate: 44100, Channels: 2}, false, ModeAACEncode},
		{media.Info{Codec: "flac", SampleRate: 44100, Channels: 2}, true, ModeMP3Encode},
	}
	for _, c := range cases {
		if got := Plan(&c.in, c.mp3); got.Mode != c.mode || got.Convert != (c.mode == ModeAACEncode || c.mode == ModeMP3Encode) {
			t.Errorf("%+v -> %+v, want %s", c.in, got, c.mode)
		}
	}
}

func TestADTSInfo(t *testing.T) {
	// two ADTS frames: AAC-LC, 44.1 kHz (index 4), stereo, 10 bytes each
	f := []byte{0xFF, 0xF1, 0x50, 0x80, 0x01, 0x5F, 0xFC, 0, 0, 0}
	frames, rate, ch, ok := adtsInfo(append(append([]byte{}, f...), f...))
	if !ok || frames != 2 || rate != 44100 || ch != 2 {
		t.Errorf("adtsInfo = %d %d %d %v", frames, rate, ch, ok)
	}
	if p := aacProps(128, 2, 44100); p != [4]byte{2, 0x50, 0x80, 0x24} {
		t.Errorf("props % x", p)
	}
}
