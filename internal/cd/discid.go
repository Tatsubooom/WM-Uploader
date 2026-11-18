// Package cd reads audio CDs (TOC, disc ID) for ripping. Work in progress: the Windows
// raw-read (IOCTL_CDROM_READ_TOC / IOCTL_CDROM_RAW_READ) is not written yet (needs a drive to test).
// The MusicBrainz lookup is meta.LookupDisc(DiscID(...), TOC(...)).
package cd

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"strings"
)

// DiscID computes the MusicBrainz disc ID. offsets are the start sectors of the audio tracks
// first..last including the 150-sector lead-in; leadout likewise (for an enhanced CD, the start
// of the data track minus 11400).
func DiscID(first, last int, leadout int, offsets []int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%02X%02X%08X", first, last, leadout)
	for i := 0; i < 99; i++ {
		v := 0
		if i < len(offsets) {
			v = offsets[i]
		}
		fmt.Fprintf(&b, "%08X", v)
	}
	h := sha1.Sum([]byte(b.String()))
	s := base64.StdEncoding.EncodeToString(h[:])
	return strings.NewReplacer("+", ".", "/", "_", "=", "-").Replace(s)
}

// TOC formats the table of contents for MusicBrainz's fuzzy lookup ("first last leadout off1 off2 ...").
func TOC(first, last int, leadout int, offsets []int) string {
	parts := []string{fmt.Sprint(first), fmt.Sprint(last), fmt.Sprint(leadout)}
	for _, o := range offsets {
		parts = append(parts, fmt.Sprint(o))
	}
	return strings.Join(parts, " ")
}
