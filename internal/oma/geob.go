package oma

import "bytes"

// ThumbnailDesc is the GEOB description SonicStage uses for embedded cover art
// (EA3FringeLib.dll matches the first 8 characters "OMG_FTHB"; spec §5.1).
const ThumbnailDesc = "OMG_FTHBL"

// GEOBFrame builds an ID3v2.3 GEOB frame with UTF-16BE strings (encoding 2):
// enc | mime\0 | filename\0\0 | description\0\0 | data
func GEOBFrame(mime, filename, desc string, data []byte) Frame {
	var b bytes.Buffer
	b.WriteByte(2)
	b.WriteString(mime)
	b.WriteByte(0)
	b.Write(utf16be(filename))
	b.Write([]byte{0, 0})
	b.Write(utf16be(desc))
	b.Write([]byte{0, 0})
	b.Write(data)
	return Frame{ID: "GEOB", Body: b.Bytes()}
}

// ThumbnailFrame wraps a JPEG as an OMG_FTHBL GEOB frame (artwork method A).
func ThumbnailFrame(jpeg []byte) Frame {
	return GEOBFrame("image/jpeg", "", ThumbnailDesc, jpeg)
}

// GEOBDesc returns the description of a GEOB frame body, or "" if it cannot be parsed.
func GEOBDesc(body []byte) string {
	if len(body) < 2 {
		return ""
	}
	p := bytes.IndexByte(body[1:], 0)
	if p < 0 {
		return ""
	}
	rest := body[1+p+1:]
	// skip filename (UTF-16, double NUL terminated, 2-byte aligned)
	i := 0
	for ; i+1 < len(rest); i += 2 {
		if rest[i] == 0 && rest[i+1] == 0 {
			break
		}
	}
	rest = rest[min(i+2, len(rest)):]
	var u []byte
	for i = 0; i+1 < len(rest); i += 2 {
		if rest[i] == 0 && rest[i+1] == 0 {
			break
		}
		u = append(u, rest[i], rest[i+1])
	}
	return decodeText(append([]byte{2}, u...))
}

// IsThumbnail reports whether f is an embedded cover frame.
func IsThumbnail(f Frame) bool {
	return f.ID == "GEOB" && len(GEOBDesc(f.Body)) >= 8 && GEOBDesc(f.Body)[:8] == ThumbnailDesc[:8]
}

// WithThumbnail returns frames with any existing thumbnail replaced by jpeg (nil removes it).
func WithThumbnail(frames []Frame, jpeg []byte) []Frame {
	out := make([]Frame, 0, len(frames)+1)
	for _, f := range frames {
		if !IsThumbnail(f) {
			out = append(out, f)
		}
	}
	if jpeg != nil {
		out = append(out, ThumbnailFrame(jpeg))
	}
	return out
}

// ReplaceTag rebuilds an OMA file with new tag frames, keeping the EA3 header and audio unchanged.
func ReplaceTag(file []byte, frames []Frame) ([]byte, error) {
	f, err := Parse(file)
	if err != nil {
		return nil, err
	}
	tag := EncodeTag(frames)
	out := make([]byte, 0, len(tag)+len(file)-f.TagLen)
	out = append(out, tag...)
	return append(out, file[f.TagLen:]...), nil
}

// GEOBData returns the payload of a GEOB frame body.
func GEOBData(body []byte) []byte {
	p := bytes.IndexByte(body[1:], 0)
	if p < 0 {
		return nil
	}
	rest := body[1+p+1:]
	for n := 0; n < 2; n++ { // filename, description (UTF-16, double NUL)
		i := 0
		for ; i+1 < len(rest); i += 2 {
			if rest[i] == 0 && rest[i+1] == 0 {
				break
			}
		}
		rest = rest[min(i+2, len(rest)):]
	}
	return rest
}
