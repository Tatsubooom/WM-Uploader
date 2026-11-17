package oma

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Codec IDs (first byte of the codec descriptor).
const (
	CodecATRAC3  byte = 0x00
	CodecATRAC3P byte = 0x01
	CodecAAC     byte = 0x02
	CodecMP3     byte = 0x03
	CodecLPCM    byte = 0x04
	CodecWMA     byte = 0x05
)

const (
	ea3HeaderLen = 0x60
	minTagLen    = 0xC00 // what JSymphonic / SonicStage files use
	// MaxTextUnits mirrors the DB limit so the tag and the DB always agree.
	MaxTextUnits = 61
)

var be = binary.BigEndian

// Meta is the track metadata stored in the ea3 tag.
type Meta struct {
	Title, Artist, Album, Genre string
	TrackNo                     int
	Year                        int
	Transferred                 time.Time
	ContentID                   [24]byte
}

// Frame is one raw ID3v2.3-style frame inside the ea3 tag.
type Frame struct {
	ID   string
	Body []byte
}

func utf16be(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		be.PutUint16(b[2*i:], v)
	}
	return b
}

func truncUnits(s string) string {
	units := 0
	for i, r := range s {
		n := 1
		if r >= 0x10000 {
			n = 2
		}
		if units+n > MaxTextUnits {
			return s[:i]
		}
		units += n
	}
	return s
}

// TextFrame builds a text frame (encoding 2 = UTF-16BE, no terminator).
func TextFrame(id, text string) Frame {
	return Frame{ID: id, Body: append([]byte{2}, utf16be(truncUnits(text))...)}
}

// TXXXFrame builds a user text frame: enc | desc | 00 00 | value.
func TXXXFrame(desc, value string) Frame {
	b := []byte{2}
	b = append(b, utf16be(desc)...)
	b = append(b, 0, 0)
	b = append(b, utf16be(value)...)
	return Frame{ID: "TXXX", Body: b}
}

// MetaFrames returns the frames written for m (same set as JSymphonic, which the device accepts).
func MetaFrames(m Meta, lengthMs uint32) []Frame {
	fs := []Frame{
		TextFrame("TIT2", m.Title),
		TextFrame("TPE1", m.Artist),
		TextFrame("TALB", m.Album),
		TextFrame("TCON", m.Genre),
		TXXXFrame("OMG_TRACK", strconv.Itoa(m.TrackNo)),
	}
	if m.Year > 0 {
		fs = append(fs, TextFrame("TYER", fmt.Sprintf("%04d", m.Year)))
	}
	if !m.Transferred.IsZero() {
		fs = append(fs, TXXXFrame("OMG_TRLDA", m.Transferred.Format("2006/01/02 15:04:05")))
	}
	fs = append(fs, TextFrame("TLEN", strconv.FormatUint(uint64(lengthMs), 10)))
	return fs
}

func syncsafe(n int) []byte {
	return []byte{byte(n>>21) & 0x7F, byte(n>>14) & 0x7F, byte(n>>7) & 0x7F, byte(n) & 0x7F}
}

// EncodeTag builds the ea3 tag, zero padded to at least 0xC00 bytes and to a multiple of 0x400
// (the alignment seen in SonicStage / JSymphonic files).
func EncodeTag(frames []Frame) []byte {
	var body bytes.Buffer
	for _, f := range frames {
		var h [10]byte
		copy(h[:], f.ID)
		be.PutUint32(h[4:], uint32(len(f.Body)))
		body.Write(h[:])
		body.Write(f.Body)
	}
	total := 10 + body.Len()
	if total < minTagLen {
		total = minTagLen
	}
	total = (total + 0x3FF) &^ 0x3FF
	b := make([]byte, total)
	copy(b, "ea3")
	b[3] = 3
	copy(b[6:], syncsafe(total-10))
	copy(b[10:], body.Bytes())
	return b
}

// EA3Header builds the 0x60-byte audio header that follows the tag.
func EA3Header(protect uint16, contentID [24]byte, props [4]byte, specific [12]byte) []byte {
	b := make([]byte, ea3HeaderLen)
	copy(b, "EA3")
	b[3] = 2
	be.PutUint16(b[4:], ea3HeaderLen)
	be.PutUint16(b[6:], protect)
	copy(b[8:0x20], contentID[:])
	copy(b[0x20:], props[:])
	copy(b[0x24:], specific[:])
	return b
}

// WrapMP3 builds a complete OMA file around the scanned MP3 stream.
func WrapMP3(m Meta, mp3 *MP3Info) []byte {
	var spec [12]byte
	be.PutUint32(spec[0:], mp3.LengthMs)
	be.PutUint32(spec[4:], uint32(mp3.Frames))
	return Wrap(m, mp3.Props(), spec, mp3.LengthMs, mp3.Audio)
}

// Wrap builds an OMA file: ea3 tag, EA3 header (unprotected) and the audio payload.
func Wrap(m Meta, props [4]byte, spec [12]byte, lengthMs uint32, audio []byte) []byte {
	tag := EncodeTag(MetaFrames(m, lengthMs))
	out := make([]byte, 0, len(tag)+ea3HeaderLen+len(audio))
	out = append(out, tag...)
	out = append(out, EA3Header(0xFFFF, m.ContentID, props, spec)...)
	return append(out, audio...)
}

// LPCMVariants are the PCM header layouts under test (spec section 6). PCM is 44.1 kHz / 16 bit /
// stereo, the only format SonicStage's WavPcmToOma broker accepts.
var LPCMVariants = map[int]struct {
	Props     [4]byte
	BigEndian bool
}{
	1: {[4]byte{CodecLPCM, 0, 0, 0}, true},
	2: {[4]byte{CodecLPCM, 0, 0x24, 0}, true}, // ATRAC-style params: 44.1 kHz (idx 1 << 13) + stereo (1 << 10)
	3: {[4]byte{CodecLPCM, 0, 0, 0}, false},
}

// LPCMSpec returns the EA3 codec-specific bytes for PCM: length in ms and the number of
// 1024-sample frames (FFmpeg's OMA demuxer reads LPCM in 1024-sample frames).
func LPCMSpec(pcmBytes int) (spec [12]byte, lengthMs uint32) {
	samples := uint64(pcmBytes / 4)
	lengthMs = uint32(samples * 1000 / 44100)
	be.PutUint32(spec[0:], lengthMs)
	be.PutUint32(spec[4:], uint32((samples+1023)/1024))
	return
}

// File is a parsed OMA file.
type File struct {
	Frames      []Frame
	TagLen      int
	Protect     uint16
	Props       [4]byte
	Specific    [12]byte
	ContentID   [24]byte
	AudioOffset int
}

// Parse reads the tag and EA3 header of an OMA file. Only the first part of the file is needed.
func Parse(b []byte) (*File, error) {
	if len(b) < 10 || string(b[:3]) != "ea3" {
		return nil, errors.New("oma: missing ea3 tag")
	}
	s := b[6:10]
	tagLen := 10 + (int(s[0]&0x7F)<<21 | int(s[1]&0x7F)<<14 | int(s[2]&0x7F)<<7 | int(s[3]&0x7F))
	if len(b) < tagLen+ea3HeaderLen {
		return nil, fmt.Errorf("oma: file too short (%d < %d)", len(b), tagLen+ea3HeaderLen)
	}
	f := &File{TagLen: tagLen}
	for p := 10; p+10 <= tagLen; {
		id := string(b[p : p+4])
		if b[p] == 0 {
			break
		}
		n := int(be.Uint32(b[p+4:]))
		if p+10+n > tagLen {
			return nil, fmt.Errorf("oma: frame %q overflows tag", id)
		}
		f.Frames = append(f.Frames, Frame{ID: id, Body: b[p+10 : p+10+n]})
		p += 10 + n
	}
	h := b[tagLen:]
	if string(h[:3]) != "EA3" {
		return nil, fmt.Errorf("oma: missing EA3 header at %#x", tagLen)
	}
	hl := int(be.Uint16(h[4:]))
	f.Protect = be.Uint16(h[6:])
	copy(f.ContentID[:], h[8:0x20])
	copy(f.Props[:], h[0x20:])
	copy(f.Specific[:], h[0x24:])
	f.AudioOffset = tagLen + hl
	return f, nil
}

func decodeText(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	enc, b := body[0], body[1:]
	if enc != 1 && enc != 2 {
		return string(bytes.TrimRight(b, "\x00"))
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, be.Uint16(b[i:]))
	}
	for len(u) > 0 && u[len(u)-1] == 0 {
		u = u[:len(u)-1]
	}
	return string(utf16.Decode(u))
}

// Text returns the value of a text frame, or of a TXXX frame when id is "TXXX:<desc>".
func (f *File) Text(id string) string {
	for _, fr := range f.Frames {
		if len(id) > 5 && id[:5] == "TXXX:" && fr.ID == "TXXX" {
			v := decodeText(fr.Body)
			desc, val, ok := cutNUL(v)
			if ok && desc == id[5:] {
				return val
			}
			continue
		}
		if fr.ID == id {
			return decodeText(fr.Body)
		}
	}
	return ""
}

func cutNUL(s string) (string, string, bool) {
	for i, r := range s {
		if r == 0 {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

// TrackNo returns OMG_TRACK as an int (0 if absent).
func (f *File) TrackNo() int {
	n, _ := strconv.Atoi(f.Text("TXXX:OMG_TRACK"))
	return n
}

// ContentIDOffset returns the file offset of the content ID inside an OMA file with the given tag length.
func ContentIDOffset(tagLen int) int64 { return int64(tagLen) + 8 }

// NewContentID returns a content ID shaped like the ones SonicStage 4.3 writes:
// 00000000 010f5000 00040000 00 XX XX 57 9d91631b XXXXXXXX (random XX).
func NewContentID() [24]byte {
	id := [24]byte{0, 0, 0, 0, 0x01, 0x0f, 0x50, 0x00, 0x00, 0x04, 0x00, 0x00, 0x00, 0, 0, 0x57, 0x9d, 0x91, 0x63, 0x1b}
	var r [6]byte
	if _, err := rand.Read(r[:]); err != nil {
		panic(err)
	}
	copy(id[13:15], r[:2])
	copy(id[20:24], r[2:])
	return id
}

// Year returns TYER as an int (0 if absent).
func (f *File) Year() int {
	n, _ := strconv.Atoi(strings.TrimSpace(f.Text("TYER")))
	return n
}
