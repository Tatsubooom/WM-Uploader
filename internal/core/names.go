package core

import (
	"fmt"
	"strings"

	"golang.org/x/text/width"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// ArtistMaxCols is the width of the artist line on the NW-S706F playback screen,
// measured on the device: 6 full-width or 12 half-width characters (it does not scroll).
const ArtistMaxCols = 12

// UnknownArtist is used when no artist is given.
const UnknownArtist = omg.UnknownArtist

// DisplayWidth counts full-width characters as 2 columns and half-width as 1.
// East Asian "ambiguous" characters (○, ×, Greek, …) are counted as full-width, as on Japanese devices.
func DisplayWidth(s string) int {
	n := 0
	for _, r := range s {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth, width.EastAsianAmbiguous:
			n += 2
		default:
			n++
		}
	}
	return n
}

// NormalizeArtist trims the name, defaults it to Unknown, and checks the display width.
func NormalizeArtist(s string) (string, error) { return NormalizeArtistMax(s, ArtistMaxCols) }

// NormalizeArtistMax is NormalizeArtist with a given width limit (0 = only the DB limit of 61 code units).
func NormalizeArtistMax(s string, maxCols int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return UnknownArtist, nil
	}
	if maxCols == 0 {
		if omg.TruncateUnits(s, omg.MaxTextUnits) != s {
			return "", fmt.Errorf("アーティスト名 %q が長すぎます（%d 文字まで）", s, omg.MaxTextUnits)
		}
		return s, nil
	}
	if w := DisplayWidth(s); w > maxCols {
		return "", fmt.Errorf("アーティスト名 %q は幅 %d です（全角 %d 文字 / 半角 %d 文字まで）", s, w, maxCols/2, maxCols)
	}
	return s, nil
}
