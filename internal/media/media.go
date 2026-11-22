// Package media wraps ffprobe / ffmpeg.
package media

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Info is the subset of ffprobe output we use.
type Info struct {
	FormatName string
	Codec      string // first audio stream codec_name, e.g. "mp3", "aac", "opus", "flac"
	Profile    string
	SampleRate int
	Channels   int
	BitRate    int // bits/s, 0 if unknown
	Duration   float64
	Tags       map[string]string // lower-cased keys; format tags override stream tags
	HasCover   bool              // attached picture stream present
}

type probeJSON struct {
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType   string            `json:"codec_type"`
		CodecName   string            `json:"codec_name"`
		Profile     string            `json:"profile"`
		SampleRate  string            `json:"sample_rate"`
		Channels    int               `json:"channels"`
		BitRate     string            `json:"bit_rate"`
		Tags        map[string]string `json:"tags"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

// Probe runs ffprobe on path.
func Probe(ctx context.Context, path string) (*Info, error) {
	out, err := command(ctx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("ffprobe %s: %s", path, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("ffprobe: %w", err)
	}
	var p probeJSON
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}
	in := &Info{FormatName: p.Format.FormatName, Tags: map[string]string{}}
	in.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	audio := false
	for _, s := range p.Streams {
		if s.Disposition.AttachedPic == 1 || s.CodecType == "video" && (s.CodecName == "mjpeg" || s.CodecName == "png") {
			in.HasCover = true
			continue
		}
		if s.CodecType != "audio" || audio {
			continue
		}
		audio = true
		in.Codec, in.Profile, in.Channels = s.CodecName, s.Profile, s.Channels
		in.SampleRate, _ = strconv.Atoi(s.SampleRate)
		in.BitRate, _ = strconv.Atoi(s.BitRate)
		for k, v := range s.Tags {
			in.Tags[strings.ToLower(k)] = v
		}
	}
	if !audio {
		return nil, fmt.Errorf("%s: no audio stream", path)
	}
	if in.BitRate == 0 {
		in.BitRate, _ = strconv.Atoi(p.Format.BitRate)
	}
	for k, v := range p.Format.Tags {
		in.Tags[strings.ToLower(k)] = v
	}
	return in, nil
}

// Tag returns the first non-empty tag among keys.
func (in *Info) Tag(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(in.Tags[k]); v != "" {
			return v
		}
	}
	return ""
}

var leadingInt = regexp.MustCompile(`^\s*(\d+)`)

// TrackNo parses "3" or "3/12".
func (in *Info) TrackNo() int {
	m := leadingInt.FindStringSubmatch(in.Tag("track", "tracknumber"))
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

var year = regexp.MustCompile(`(19|20)\d\d`)

// Year parses the first plausible year from date-like tags.
func (in *Info) Year() int {
	m := year.FindString(in.Tag("date", "year", "originaldate", "tdrc", "tyer"))
	n, _ := strconv.Atoi(m)
	return n
}

// TranscodeMP3 converts src to a 44.1 kHz CBR MP3 without tags (the device only plays 44.1 kHz MP3 correctly).
func TranscodeMP3(ctx context.Context, src, dst string, kbps int, channels int) error {
	args := []string{"-v", "error", "-y", "-i", src, "-vn", "-map", "0:a:0", "-map_metadata", "-1",
		"-ar", "44100"}
	if channels > 2 || channels <= 0 {
		args = append(args, "-ac", "2")
	}
	args = append(args, "-c:a", "libmp3lame", "-b:a", fmt.Sprintf("%dk", kbps), "-id3v2_version", "0", "-f", "mp3", dst)
	out, err := command(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Available reports whether ffmpeg and ffprobe are on PATH.
func Available() error {
	for _, b := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(b); err != nil {
			return fmt.Errorf("%s が見つかりません（PATH に追加してください）", b)
		}
	}
	return nil
}

// ExtractCover returns the first attached picture of src as JPEG bytes.
func ExtractCover(ctx context.Context, src string) ([]byte, error) {
	out, err := command(ctx, "ffmpeg", "-v", "error", "-i", src, "-an", "-map", "0:v:0",
		"-frames:v", "1", "-c:v", "mjpeg", "-f", "image2pipe", "-").Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg cover: %w", err)
	}
	return out, nil
}

// LosslessCodecs are the source codecs worth keeping lossless.
var LosslessCodecs = map[string]bool{"flac": true, "alac": true, "wavpack": true, "ape": true, "tta": true,
	"pcm_s16le": true, "pcm_s16be": true, "pcm_s24le": true, "pcm_s24be": true, "pcm_s32le": true,
	"pcm_f32le": true, "pcm_u8": true, "pcm_s8": true}

// CopyADTS rewraps the AAC stream of src as ADTS without re-encoding.
func CopyADTS(ctx context.Context, src, dst string) error {
	out, err := command(ctx, "ffmpeg", "-v", "error", "-y", "-i", src, "-vn", "-map", "0:a:0",
		"-map_metadata", "-1", "-c:a", "copy", "-f", "adts", dst).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// TranscodeAAC encodes src to AAC-LC at 44.1 kHz (ADTS).
func TranscodeAAC(ctx context.Context, src, dst string, kbps, channels int) error {
	args := []string{"-v", "error", "-y", "-i", src, "-vn", "-map", "0:a:0", "-map_metadata", "-1", "-ar", "44100"}
	if channels > 2 || channels <= 0 {
		args = append(args, "-ac", "2")
	}
	args = append(args, "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", kbps), "-f", "adts", dst)
	out, err := command(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// CutCopy copies the audio of src between start and end seconds (end <= 0 = to the end) into dst
// without re-encoding. -ss/-to are input options, so both are on the source timeline.
// AAC cuts land on frame boundaries (~23 ms).
func CutCopy(ctx context.Context, src, dst string, start, end float64) error {
	args := []string{"-v", "error", "-y", "-ss", strconv.FormatFloat(start, 'f', 3, 64)}
	if end > start {
		args = append(args, "-to", strconv.FormatFloat(end, 'f', 3, 64))
	}
	args = append(args, "-i", src, "-vn", "-map", "0:a:0", "-map_metadata", "-1", "-c:a", "copy", dst)
	out, err := command(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// command runs ffmpeg / ffprobe without a console and, for ffmpeg, without reading the keyboard
// (-nostdin), so typing in the app can never stop a conversion.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if name == "ffmpeg" {
		args = append([]string{"-nostdin"}, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	hide(cmd)
	return cmd
}
