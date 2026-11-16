// Package oma builds and parses Sony OMA files (ea3 tag + EA3 header + audio).
// See docs/spec/omgaudio-format.md §4.
package oma

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// MP3Info describes a scanned MPEG audio stream.
type MP3Info struct {
	VersionBits  byte // raw header bits: 3=MPEG1, 2=MPEG2, 0=MPEG2.5
	LayerBits    byte // raw header bits: 1=Layer III
	SampleRate   int
	SRIndex      byte
	ChannelMode  byte // 0 stereo, 1 joint, 2 dual, 3 mono
	Frames       int  // audio frames, excluding a Xing/Info/VBRI frame
	SamplesPerFr int
	VBR          bool
	AvgKbps      int
	BitrateIndex byte // CBR: actual; VBR: nearest to average
	LengthMs     uint32
	Audio        []byte // frame data (tags stripped, Xing frame kept)
}

var (
	mp3Bitrates = [2][16]int{
		{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}, // MPEG1 L3
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},     // MPEG2/2.5 L3
	}
	mp3Rates = map[byte][3]int{3: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 0: {11025, 12000, 8000}}
)

type frameHdr struct {
	ver, layer, brIdx, srIdx, pad, chMode byte
	size, spf, rate                       int
}

func parseHdr(b []byte) (frameHdr, bool) {
	var h frameHdr
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return h, false
	}
	h.ver = (b[1] >> 3) & 3
	h.layer = (b[1] >> 1) & 3
	h.brIdx = b[2] >> 4
	h.srIdx = (b[2] >> 2) & 3
	h.pad = (b[2] >> 1) & 1
	h.chMode = b[3] >> 6
	if h.ver == 1 || h.layer != 1 || h.brIdx == 0 || h.brIdx == 15 || h.srIdx == 3 {
		return h, false // reserved, not layer III, free-format or bad
	}
	h.rate = mp3Rates[h.ver][h.srIdx]
	table := 0
	h.spf = 1152
	coef := 144
	if h.ver != 3 {
		table, h.spf, coef = 1, 576, 72
	}
	kbps := mp3Bitrates[table][h.brIdx]
	h.size = coef*kbps*1000/h.rate + int(h.pad)
	return h, true
}

func (h frameHdr) kbps() int {
	t := 0
	if h.ver != 3 {
		t = 1
	}
	return mp3Bitrates[t][h.brIdx]
}

// stripTags removes a leading ID3v2 tag and trailing ID3v1 / APEv2 tags.
func stripTags(b []byte) []byte {
	for len(b) >= 10 && bytes.Equal(b[:3], []byte("ID3")) {
		s := b[6:10]
		n := 10 + (int(s[0]&0x7F)<<21 | int(s[1]&0x7F)<<14 | int(s[2]&0x7F)<<7 | int(s[3]&0x7F))
		if b[5]&0x10 != 0 {
			n += 10 // footer
		}
		if n > len(b) {
			return nil
		}
		b = b[n:]
	}
	if len(b) >= 128 && bytes.Equal(b[len(b)-128:len(b)-125], []byte("TAG")) {
		b = b[:len(b)-128]
	}
	if len(b) >= 32 && bytes.Equal(b[len(b)-32:len(b)-24], []byte("APETAGEX")) {
		n := int(binary.LittleEndian.Uint32(b[len(b)-20:])) // includes footer, excludes header
		flags := binary.LittleEndian.Uint32(b[len(b)-12:])
		if flags&0x80000000 != 0 {
			n += 32
		}
		if n <= len(b) {
			b = b[:len(b)-n]
		}
	}
	return b
}

// xingOffset returns where a Xing/Info tag would start inside the first frame.
func xingOffset(h frameHdr) int {
	mono := h.chMode == 3
	switch {
	case h.ver == 3 && !mono:
		return 4 + 32
	case h.ver == 3 && mono, h.ver != 3 && !mono:
		return 4 + 17
	default:
		return 4 + 9
	}
}

// ScanMP3 parses an MP3 file (with or without tags).
func ScanMP3(file []byte) (*MP3Info, error) {
	b := stripTags(file)
	// find the first frame that is followed by a valid frame
	start := -1
	for i := 0; i+4 <= len(b) && i < 64*1024; i++ {
		h, ok := parseHdr(b[i:])
		if !ok {
			continue
		}
		if n, ok := parseHdr(b[min(i+h.size, len(b)):]); ok && n.ver == h.ver && n.srIdx == h.srIdx {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, errors.New("oma: no MPEG Layer III frames found")
	}
	first, _ := parseHdr(b[start:])
	info := &MP3Info{
		VersionBits: first.ver, LayerBits: first.layer, SampleRate: first.rate,
		SRIndex: first.srIdx, ChannelMode: first.chMode, SamplesPerFr: first.spf,
	}
	p := start
	var audioBytes, bitsum int
	brSeen := map[byte]bool{}
	skippedTag := false
	for p+4 <= len(b) {
		h, ok := parseHdr(b[p:])
		if !ok || h.ver != first.ver || h.srIdx != first.srIdx || p+h.size > len(b) {
			break
		}
		if p == start {
			fr := b[p : p+h.size]
			o := xingOffset(h)
			if o+4 <= len(fr) {
				switch string(fr[o : o+4]) {
				case "Xing":
					info.VBR, skippedTag = true, true
				case "Info":
					skippedTag = true
				}
			}
			if 36+4 <= len(fr) && string(fr[36:40]) == "VBRI" {
				info.VBR, skippedTag = true, true
			}
			if skippedTag {
				p += h.size
				continue
			}
		}
		info.Frames++
		audioBytes += h.size
		bitsum += h.kbps()
		brSeen[h.brIdx] = true
		p += h.size
	}
	if info.Frames == 0 {
		return nil, errors.New("oma: MP3 has no audio frames")
	}
	if len(brSeen) > 1 {
		info.VBR = true
	}
	info.Audio = b[start:p]
	ms := uint64(info.Frames) * uint64(info.SamplesPerFr) * 1000 / uint64(info.SampleRate)
	info.LengthMs = uint32(ms)
	info.AvgKbps = bitsum / info.Frames
	info.BitrateIndex = nearestBitrateIndex(first.ver, info.AvgKbps)
	if !info.VBR {
		info.BitrateIndex = first.brIdx
	}
	_ = audioBytes
	return info, nil
}

func nearestBitrateIndex(ver byte, kbps int) byte {
	t := 0
	if ver != 3 {
		t = 1
	}
	best, bestD := byte(1), 1<<30
	for i := 1; i < 15; i++ {
		d := mp3Bitrates[t][i] - kbps
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = byte(i), d
		}
	}
	return best
}

// Props returns the 4-byte codec descriptor (spec §4.2) for this stream.
func (m *MP3Info) Props() [4]byte {
	mode := byte(0x80)
	if m.VBR {
		mode = 0x90
	}
	ch := byte(0x10)
	if m.ChannelMode == 3 {
		ch = 0x30
	}
	return [4]byte{CodecMP3, mode, m.VersionBits<<6 | m.LayerBits<<4 | m.BitrateIndex, ch}
}

// String summarises the stream.
func (m *MP3Info) String() string {
	mode := "CBR"
	if m.VBR {
		mode = "VBR"
	}
	ver := map[byte]string{3: "MPEG1", 2: "MPEG2", 0: "MPEG2.5"}[m.VersionBits]
	return fmt.Sprintf("%s L3 %dHz %s %dkbps %d frames %dms", ver, m.SampleRate, mode, m.AvgKbps, m.Frames, m.LengthMs)
}
