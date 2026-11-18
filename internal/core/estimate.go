package core

import "github.com/Tatsubooom/WM-Uploader/internal/media"

// trackOverhead is added to every track: the ea3 tag (0xC00 or more), the EA3 header, the embedded
// 200px cover (~15 KB) and on average half a FAT32 cluster of slack.
const trackOverhead = 40 << 10

// EstimateBytes estimates how much space the track takes on the device after the planned
// conversion. fileSize is used when the bit rate is unknown.
func EstimateBytes(in *media.Info, p PlanResult, fileSize int64, kbps int) int64 {
	if kbps <= 0 {
		kbps = 320
	}
	var audio int64
	switch p.Mode {
	case ModeMP3Copy, ModeAACCopy:
		if in.BitRate > 0 && in.Duration > 0 {
			audio = int64(float64(in.BitRate) * in.Duration / 8)
		} else {
			audio = fileSize
		}
	default:
		audio = int64(float64(kbps*1000) * in.Duration / 8)
	}
	return audio + trackOverhead
}
