package oma

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParseJSymphonicHeader(t *testing.T) {
	b, err := os.ReadFile("testdata/jsymphonic_header.bin")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.TagLen != 0xC00 || f.AudioOffset != 0xC60 {
		t.Errorf("tagLen=%#x audio=%#x", f.TagLen, f.AudioOffset)
	}
	if f.Text("TIT2") != "." || f.Text("TPE1") != "Music" || f.Text("TALB") != "yt-dlp" {
		t.Errorf("text frames: %q %q %q", f.Text("TIT2"), f.Text("TPE1"), f.Text("TALB"))
	}
	if f.Text("TXXX:OMG_TRLDA") != "0000/01/01 00:00:00" || f.TrackNo() != 0 || f.Text("TLEN") != "185000" {
		t.Errorf("txxx: %q %d %q", f.Text("TXXX:OMG_TRLDA"), f.TrackNo(), f.Text("TLEN"))
	}
	if f.Protect != 0xFFFF || f.Props != [4]byte{3, 0x90, 0xDD, 0x10} {
		t.Errorf("protect=%#x props=%x", f.Protect, f.Props)
	}
	if be.Uint32(f.Specific[0:]) != 185000 || be.Uint32(f.Specific[4:]) != 7710 {
		t.Errorf("specific = %x", f.Specific)
	}
}

// Frames written by JSymphonic must come out byte-identical from our encoder.
func TestTagFramesMatchJSymphonic(t *testing.T) {
	b, _ := os.ReadFile("testdata/jsymphonic_header.bin")
	f, _ := Parse(b)
	ours := EncodeTag([]Frame{
		TextFrame("TIT2", "."), TextFrame("TPE1", "Music"), TextFrame("TALB", "yt-dlp"),
		TextFrame("TCON", "unknown genre (JStitle)"), TXXXFrame("OMG_TRACK", "0"),
		TextFrame("TYER", "0000"), TXXXFrame("OMG_TRLDA", "0000/01/01 00:00:00"), TextFrame("TLEN", "185000"),
	})
	if !bytes.Equal(ours, b[:0xC00]) {
		g, _ := Parse(append(ours, b[0xC00:]...))
		t.Errorf("tag differs; ours has %d frames, theirs %d", len(g.Frames), len(f.Frames))
	}
}

func ffmpeg(t *testing.T, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found")
	}
	out, err := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
}

func TestScanAndWrapMP3(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name  string
		args  []string
		rate  int
		vbr   bool
		mono  bool
		props [4]byte
	}{
		{"cbr441", []string{"-ar", "44100", "-ac", "2", "-b:a", "192k"}, 44100, false, false, [4]byte{3, 0x80, 0xDB, 0x10}},
		{"vbr48", []string{"-ar", "48000", "-ac", "2", "-q:a", "2"}, 48000, true, false, [4]byte{}},
		{"mono", []string{"-ar", "44100", "-ac", "1", "-b:a", "64k"}, 44100, false, true, [4]byte{3, 0x80, 0xD5, 0x30}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, c.name+".mp3")
			args := append([]string{"-f", "lavfi", "-i", "sine=frequency=440:duration=5"}, c.args...)
			args = append(args, "-c:a", "libmp3lame", "-metadata", "title=テスト", p)
			ffmpeg(t, args...)
			raw, _ := os.ReadFile(p)
			info, err := ScanMP3(raw)
			if err != nil {
				t.Fatal(err)
			}
			if info.SampleRate != c.rate || info.VBR != c.vbr || (info.ChannelMode == 3) != c.mono {
				t.Errorf("info = %s mode=%d", info, info.ChannelMode)
			}
			if info.LengthMs < 4900 || info.LengthMs > 5200 {
				t.Errorf("length = %d", info.LengthMs)
			}
			if c.props != [4]byte{} && info.Props() != c.props {
				t.Errorf("props = %x want %x", info.Props(), c.props)
			}
			oma := WrapMP3(Meta{Title: "テスト😀", Artist: "A", Album: "B", TrackNo: 3, Transferred: time.Now()}, info)
			f, err := Parse(oma)
			if err != nil {
				t.Fatal(err)
			}
			if f.Text("TIT2") != "テスト😀" || f.TrackNo() != 3 || f.Props != info.Props() {
				t.Errorf("parsed back: %q %d %x", f.Text("TIT2"), f.TrackNo(), f.Props)
			}
			if !bytes.Equal(oma[f.AudioOffset:], info.Audio) {
				t.Error("audio payload changed")
			}
			// FFmpeg's OMA demuxer must accept the file.
			op := filepath.Join(dir, c.name+".oma")
			os.WriteFile(op, oma, 0o644)
			if d := probeDuration(t, op); d < 4.8 || d > 5.3 {
				t.Errorf("ffprobe duration = %v", d)
			}
		})
	}
}

func probeDuration(t *testing.T, p string) float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration,format_name", "-of", "json", p).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	var r struct {
		Format struct {
			Duration   string `json:"duration"`
			FormatName string `json:"format_name"`
		} `json:"format"`
	}
	json.Unmarshal(out, &r)
	if r.Format.FormatName != "oma" {
		t.Errorf("format = %q", r.Format.FormatName)
	}
	d, _ := strconv.ParseFloat(r.Format.Duration, 64)
	return d
}

func TestStripTagsAndGarbage(t *testing.T) {
	if _, err := ScanMP3([]byte("not an mp3 at all, just text")); err == nil {
		t.Error("expected error")
	}
}

func TestThumbnailRoundTrip(t *testing.T) {
	base, _ := os.ReadFile("testdata/jsymphonic_header.bin")
	audio := append(append([]byte(nil), base...), 0xFF, 0xFB, 0x54, 0x64) // header + fake audio bytes
	jpg := bytes.Repeat([]byte{0xFF, 0xD8, 1, 2, 3}, 20000)               // 100 KB payload
	f0, _ := Parse(audio)
	b, err := ReplaceTag(audio, WithThumbnail(f0.Frames, jpg))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.TagLen%0x400 != 0 || !bytes.Equal(b[f.AudioOffset:], []byte{0xFF, 0xFB, 0x54, 0x64}) {
		t.Errorf("tagLen=%#x, audio changed", f.TagLen)
	}
	n := 0
	for _, fr := range f.Frames {
		if IsThumbnail(fr) {
			n++
			if GEOBDesc(fr.Body) != ThumbnailDesc || !bytes.Equal(GEOBData(fr.Body), jpg) {
				t.Errorf("desc=%q data len=%d", GEOBDesc(fr.Body), len(GEOBData(fr.Body)))
			}
			if !bytes.HasPrefix(fr.Body, append([]byte{2}, "image/jpeg\x00\x00\x00O"...)) {
				t.Errorf("unexpected GEOB layout: % x", fr.Body[:24])
			}
		}
	}
	if n != 1 || f.Text("TIT2") != "." {
		t.Errorf("thumbnails=%d title=%q", n, f.Text("TIT2"))
	}
	// replacing again keeps exactly one; removing drops it
	b2, _ := ReplaceTag(b, WithThumbnail(f.Frames, []byte{1}))
	f2, _ := Parse(b2)
	b3, _ := ReplaceTag(b2, WithThumbnail(f2.Frames, nil))
	f3, _ := Parse(b3)
	if len(f2.Frames) != len(f.Frames) || len(f3.Frames) != len(f.Frames)-1 {
		t.Errorf("frames: %d %d %d", len(f.Frames), len(f2.Frames), len(f3.Frames))
	}
}
