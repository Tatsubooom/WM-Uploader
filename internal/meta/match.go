package meta

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Local is a track waiting to be transferred, as known from its file.
type Local struct {
	Title      string
	DurationMs int
	TrackNo    int // from the tags, 0 if unknown
}

func normTitle(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// Match assigns release tracks to local tracks and returns, for each local track, the index
// in rel (or -1). In order: same title (ignoring case, width and punctuation), then same
// track number with a close length, then the position when both lists have the same length,
// then the closest length within 3 seconds.
func Match(local []Local, rel []Track) []int {
	out := make([]int, len(local))
	used := make([]bool, len(rel))
	for i := range out {
		out[i] = -1
	}
	take := func(i, j int) { out[i], used[j] = j, true }
	// 1. title
	for i, l := range local {
		n := normTitle(l.Title)
		if n == "" {
			continue
		}
		for j, r := range rel {
			if !used[j] && normTitle(r.Title) == n {
				take(i, j)
				break
			}
		}
	}
	// 2. track number on a single-disc release, length within 5 s when both are known
	discs := map[int]bool{}
	for _, r := range rel {
		discs[r.Disc] = true
	}
	if len(discs) <= 1 {
		for i, l := range local {
			if out[i] >= 0 || l.TrackNo <= 0 {
				continue
			}
			for j, r := range rel {
				if !used[j] && r.Number == l.TrackNo && (r.LengthMs == 0 || l.DurationMs == 0 || absDiff(r.LengthMs, l.DurationMs) <= 5000) {
					take(i, j)
					break
				}
			}
		}
	}
	// 3. position, when the counts agree
	if len(local) == len(rel) {
		for i := range local {
			if out[i] < 0 && !used[i] {
				take(i, i)
			}
		}
	}
	// 4. closest length
	for i, l := range local {
		if out[i] >= 0 || l.DurationMs == 0 {
			continue
		}
		best, bd := -1, 3001
		for j, r := range rel {
			if d := absDiff(r.LengthMs, l.DurationMs); !used[j] && r.LengthMs > 0 && d < bd {
				best, bd = j, d
			}
		}
		if best >= 0 {
			take(i, best)
		}
	}
	return out
}
