package core

import (
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/media"
)

func TestEstimateBytes(t *testing.T) {
	in := &media.Info{Codec: "flac", SampleRate: 44100, Channels: 2, Duration: 200}
	got := EstimateBytes(in, Plan(in, false), 30<<20, 0)
	if want := int64(320000*200/8) + trackOverhead; got != want {
		t.Errorf("encode: %d, want %d", got, want)
	}
	in = &media.Info{Codec: "mp3", SampleRate: 44100, Channels: 2, Duration: 100, BitRate: 128000}
	if got := EstimateBytes(in, Plan(in, false), 0, 0); got != 1600000+trackOverhead {
		t.Errorf("copy: %d", got)
	}
	in.BitRate = 0
	if got := EstimateBytes(in, Plan(in, false), 1234, 0); got != 1234+trackOverhead {
		t.Errorf("copy without bit rate: %d", got)
	}
}
