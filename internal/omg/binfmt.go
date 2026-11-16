// Package omg reads and writes the OMGAUDIO database used by Sony NW Walkmans
// (Generation 7, e.g. NW-S706F). See docs/spec/omgaudio-format.md.
//
// All integers are big-endian; all strings are UTF-16BE.
package omg

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf16"
)

// FrameSize is the fixed size of a tagged text field ("frame") inside DB elements.
const FrameSize = 0x80

// MaxTextUnits is the maximum number of UTF-16 code units a frame can hold.
const MaxTextUnits = (FrameSize - 6) / 2 // 61

var be = binary.BigEndian

// Class is one class (block) of a DB table.
type Class struct {
	Magic    string
	Size     int // element size in bytes
	Aux1     uint32
	Aux2     uint32
	Elements [][]byte
	// Length is the class length declared in the table's class description
	// (header + elements + padding). If 0 when encoding, the minimal length is used.
	Length int
}

// Table is a whole DB file.
type Table struct {
	Magic string
	// Version overrides bytes 4-7 of the header (default 01 01 00 00; AFMNTLOG/EXCNTINF/EXCNTMTA use 01 00 00 00).
	Version *[4]byte
	Classes []Class
	// Offsets declared in the class descriptions. If nil when encoding,
	// classes are laid out back to back starting at 0x10+0x10*len(Classes).
	Offsets []int
}

func putMagic(b []byte, m string) {
	if len(m) != 4 {
		panic("omg: magic must be 4 bytes: " + m)
	}
	copy(b, m)
}

// Encode serialises the table.
func (t *Table) Encode() []byte {
	n := len(t.Classes)
	offsets := t.Offsets
	if offsets == nil {
		offsets = make([]int, n)
		off := 0x10 + 0x10*n
		for i := range t.Classes {
			offsets[i] = off
			off += t.Classes[i].length()
		}
	}
	total := 0
	for i := range t.Classes {
		if end := offsets[i] + t.Classes[i].length(); end > total {
			total = end
		}
	}
	b := make([]byte, total)
	putMagic(b[0:], t.Magic)
	b[4], b[5] = 1, 1
	if t.Version != nil {
		copy(b[4:8], t.Version[:])
	}
	b[8] = byte(n)
	for i := range t.Classes {
		c := &t.Classes[i]
		d := b[0x10+0x10*i:]
		putMagic(d, c.Magic)
		be.PutUint32(d[4:], uint32(offsets[i]))
		be.PutUint32(d[8:], uint32(c.length()))
		h := b[offsets[i]:]
		putMagic(h, c.Magic)
		be.PutUint16(h[4:], uint16(len(c.Elements)))
		be.PutUint16(h[6:], uint16(c.Size))
		be.PutUint32(h[8:], c.Aux1)
		be.PutUint32(h[12:], c.Aux2)
		p := offsets[i] + 0x10
		for _, e := range c.Elements {
			copy(b[p:p+c.Size], e)
			p += c.Size
		}
	}
	return b
}

func (c *Class) length() int {
	if c.Length != 0 {
		return c.Length
	}
	return 0x10 + c.Size*len(c.Elements)
}

// ParseTable parses a DB file.
func ParseTable(b []byte) (*Table, error) {
	if len(b) < 0x10 {
		return nil, errors.New("omg: file too short")
	}
	t := &Table{Magic: string(b[0:4])}
	n := int(b[8])
	if n < 1 || n > 4 || len(b) < 0x10+0x10*n {
		return nil, fmt.Errorf("omg: %s: bad class count %d", t.Magic, n)
	}
	for i := 0; i < n; i++ {
		d := b[0x10+0x10*i:]
		off := int(be.Uint32(d[4:]))
		length := int(be.Uint32(d[8:]))
		if off+0x10 > len(b) {
			return nil, fmt.Errorf("omg: %s: class %d out of range", t.Magic, i)
		}
		h := b[off:]
		c := Class{
			Magic:  string(h[0:4]),
			Size:   int(be.Uint16(h[6:])),
			Aux1:   be.Uint32(h[8:]),
			Aux2:   be.Uint32(h[12:]),
			Length: length,
		}
		count := int(be.Uint16(h[4:]))
		p := off + 0x10
		if p+count*c.Size > len(b) {
			return nil, fmt.Errorf("omg: %s/%s: %d elements of %d bytes overflow file", t.Magic, c.Magic, count, c.Size)
		}
		for j := 0; j < count; j++ {
			c.Elements = append(c.Elements, append([]byte(nil), b[p:p+c.Size]...))
			p += c.Size
		}
		t.Classes = append(t.Classes, c)
		t.Offsets = append(t.Offsets, off)
	}
	return t, nil
}

// Class returns the class with the given magic, or nil.
func (t *Table) Class(magic string) *Class {
	for i := range t.Classes {
		if t.Classes[i].Magic == magic {
			return &t.Classes[i]
		}
	}
	return nil
}

// TruncateUnits truncates s to at most max UTF-16 code units without splitting a surrogate pair.
func TruncateUnits(s string, max int) string {
	units := 0
	for i, r := range s {
		n := 1
		if r >= 0x10000 {
			n = 2
		}
		if units+n > max {
			return s[:i]
		}
		units += n
	}
	return s
}

// EncodeUTF16BE encodes s as UTF-16BE without BOM or terminator.
func EncodeUTF16BE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		be.PutUint16(b[2*i:], v)
	}
	return b
}

// DecodeUTF16BE decodes UTF-16BE up to the first NUL unit.
func DecodeUTF16BE(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		v := be.Uint16(b[i:])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

// Frame is a tagged text field.
type Frame struct {
	ID   string
	Text string
}

// EncodeFrame writes a 0x80-byte frame, truncating text to MaxTextUnits.
func EncodeFrame(dst []byte, f Frame) {
	putMagic(dst, f.ID)
	be.PutUint16(dst[4:], 2)
	copy(dst[6:FrameSize], EncodeUTF16BE(TruncateUnits(f.Text, MaxTextUnits)))
}

// DecodeFrame reads a 0x80-byte frame.
func DecodeFrame(src []byte) Frame {
	return Frame{ID: string(src[0:4]), Text: DecodeUTF16BE(src[6:FrameSize])}
}

// recordHeader is the 16-byte prefix of GPFB/GTFB/CNFB elements.
type recordHeader struct {
	Pre    [8]byte // CNFB: 00 00 | protect u16 | fileProps u32 ; others: zero
	Key    uint32  // total play time in ms
	Frames int
}

func encodeRecord(size int, h recordHeader, frames []Frame) []byte {
	b := make([]byte, size)
	copy(b, h.Pre[:])
	be.PutUint32(b[8:], h.Key)
	be.PutUint16(b[12:], uint16(len(frames)))
	be.PutUint16(b[14:], FrameSize)
	for i, f := range frames {
		EncodeFrame(b[0x10+i*FrameSize:], f)
	}
	return b
}

func decodeRecord(b []byte) (recordHeader, []Frame) {
	var h recordHeader
	copy(h.Pre[:], b[:8])
	h.Key = be.Uint32(b[8:])
	h.Frames = int(be.Uint16(b[12:]))
	fs := int(be.Uint16(b[14:]))
	var frames []Frame
	if fs == 0 {
		fs = FrameSize
	}
	for i := 0; i < h.Frames && 0x10+(i+1)*fs <= len(b); i++ {
		frames = append(frames, DecodeFrame(b[0x10+i*fs:]))
	}
	return h, frames
}
