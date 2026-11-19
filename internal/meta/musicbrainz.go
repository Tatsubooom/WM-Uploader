// Package meta looks up album and track information on MusicBrainz and covers on the
// Cover Art Archive. Only public read-only endpoints are used; no account or key is needed.
package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Endpoints (variables so tests can point them at a local server).
var (
	MBBase  = "https://musicbrainz.org/ws/2"
	CAABase = "https://coverartarchive.org"
)

// UserAgent identifies the app as MusicBrainz asks; it carries no personal information.
const UserAgent = "WM-Uploader/1.0 (Walkman transfer tool; +https://musicbrainz.org/doc/MusicBrainz_API)"

var client = &http.Client{Timeout: 20 * time.Second}

// MusicBrainz allows one request per second per client.
var (
	rateMu   sync.Mutex
	lastCall time.Time
	minGap   = 1100 * time.Millisecond
	retryGap = 1500 * time.Millisecond
)

func wait(ctx context.Context) error {
	rateMu.Lock()
	defer rateMu.Unlock()
	if d := minGap - time.Since(lastCall); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	lastCall = time.Now()
	return nil
}

func get(ctx context.Context, u string, rateLimited bool) ([]byte, int, error) {
	if rateLimited {
		if err := wait(ctx); err != nil {
			return nil, 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return b, resp.StatusCode, err
}

func getJSON(ctx context.Context, path string, q url.Values, v any) error {
	q.Set("fmt", "json")
	var (
		b    []byte
		code int
		err  error
	)
	// 503 is MusicBrainz's rate limiting, often transient under load: retry with backoff
	for try := 0; try < 4; try++ {
		if try > 0 {
			select {
			case <-time.After(time.Duration(try) * retryGap):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		b, code, err = get(ctx, MBBase+path+"?"+q.Encode(), true)
		if err != nil {
			return fmt.Errorf("MusicBrainz に接続できません: %w", err)
		}
		if code != http.StatusServiceUnavailable && code != http.StatusTooManyRequests {
			break
		}
	}
	switch {
	case code == http.StatusServiceUnavailable || code == http.StatusTooManyRequests:
		return errors.New("MusicBrainz が混み合っています。少し待ってからもう一度試してください")
	case code == http.StatusNotFound:
		return errors.New("MusicBrainz に見つかりませんでした")
	case code != http.StatusOK:
		return fmt.Errorf("MusicBrainz: HTTP %d", code)
	}
	return json.Unmarshal(b, v)
}

// ---- JSON shapes (only the fields used) ----

type mbCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
}

func creditName(cs []mbCredit) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Name + c.JoinPhrase)
	}
	return strings.TrimSpace(b.String())
}

type mbTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type mbRelease struct {
	ID           string     `json:"id"`
	Score        int        `json:"score"`
	Title        string     `json:"title"`
	Date         string     `json:"date"`
	Country      string     `json:"country"`
	TrackCount   int        `json:"track-count"`
	ArtistCredit []mbCredit `json:"artist-credit"`
	ReleaseGroup struct {
		ID          string  `json:"id"`
		PrimaryType string  `json:"primary-type"`
		Genres      []mbTag `json:"genres"`
	} `json:"release-group"`
	Media []struct {
		Position   int    `json:"position"`
		Format     string `json:"format"`
		TrackCount int    `json:"track-count"`
		Tracks     []struct {
			Position     int        `json:"position"`
			Number       string     `json:"number"`
			Title        string     `json:"title"`
			Length       int        `json:"length"`
			ArtistCredit []mbCredit `json:"artist-credit"`
		} `json:"tracks"`
	} `json:"media"`
	Genres      []mbTag `json:"genres"`
	CoverArtArc struct {
		Front bool `json:"front"`
	} `json:"cover-art-archive"`
}

// Release is a search result.
type Release struct {
	ID             string `json:"id"`
	ReleaseGroupID string `json:"releaseGroupId"`
	Title          string `json:"title"`
	Artist         string `json:"artist"`
	Date           string `json:"date"`
	Country        string `json:"country"`
	Format         string `json:"format"` // e.g. "CD", "2×CD", "Digital Media"
	Type           string `json:"type"`   // Album, Single, EP...
	TrackCount     int    `json:"trackCount"`
	Score          int    `json:"score"`
}

// Track is one track of a release, in disc order.
type Track struct {
	Disc     int    `json:"disc"`
	Number   int    `json:"number"` // position on the disc
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	LengthMs int    `json:"lengthMs"`
}

// ReleaseDetail is a release with its tracks.
type ReleaseDetail struct {
	Release
	Genre  string  `json:"genre"`
	Tracks []Track `json:"tracks"`
}

func (r *mbRelease) summary() Release {
	out := Release{ID: r.ID, ReleaseGroupID: r.ReleaseGroup.ID, Title: r.Title, Artist: creditName(r.ArtistCredit),
		Date: r.Date, Country: r.Country, Type: r.ReleaseGroup.PrimaryType, TrackCount: r.TrackCount, Score: r.Score}
	formats := map[string]int{}
	var order []string
	n := 0
	for _, m := range r.Media {
		f := m.Format
		if f == "" {
			f = "?"
		}
		if formats[f] == 0 {
			order = append(order, f)
		}
		formats[f]++
		if len(m.Tracks) > 0 {
			n += len(m.Tracks)
		} else {
			n += m.TrackCount
		}
	}
	var parts []string
	for _, f := range order {
		if c := formats[f]; c > 1 {
			parts = append(parts, fmt.Sprintf("%d×%s", c, f))
		} else {
			parts = append(parts, f)
		}
	}
	out.Format = strings.Join(parts, " + ")
	if out.TrackCount == 0 {
		out.TrackCount = n
	}
	return out
}

// ---- search ----

// luceneEscape quotes a phrase for the MusicBrainz (Lucene) query syntax.
func luceneEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(strings.TrimSpace(s)) + `"`
}

// SearchReleases finds releases by album title and (optionally) artist. tracks > 0 prefers
// releases with that number of tracks.
func SearchReleases(ctx context.Context, album, artist string, tracks, limit int) ([]Release, error) {
	album, artist = strings.TrimSpace(album), strings.TrimSpace(artist)
	if album == "" && artist == "" {
		return nil, errors.New("アルバム名かアーティスト名を入力してください")
	}
	var q []string
	if album != "" {
		q = append(q, "release:"+luceneEscape(album))
	}
	if artist != "" {
		q = append(q, "artist:"+luceneEscape(artist))
	}
	if limit <= 0 {
		limit = 15
	}
	var res struct {
		Releases []mbRelease `json:"releases"`
	}
	if err := getJSON(ctx, "/release", url.Values{"query": {strings.Join(q, " AND ")}, "limit": {fmt.Sprint(limit)}}, &res); err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(res.Releases))
	for i := range res.Releases {
		out = append(out, res.Releases[i].summary())
	}
	if tracks > 0 { // same score: the one with the right number of tracks first
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Score != out[j].Score {
				return out[i].Score > out[j].Score
			}
			return (out[i].TrackCount == tracks) && out[j].TrackCount != tracks
		})
	}
	return out, nil
}

// GetRelease loads a release with its track list and genre.
func GetRelease(ctx context.Context, id string) (*ReleaseDetail, error) {
	if !validMBID(id) {
		return nil, errors.New("MusicBrainz の ID が不正です")
	}
	var r mbRelease
	if err := getJSON(ctx, "/release/"+id, url.Values{"inc": {"recordings artist-credits genres release-groups"}}, &r); err != nil {
		return nil, err
	}
	d := &ReleaseDetail{Release: r.summary(), Genre: topGenre(r.Genres, r.ReleaseGroup.Genres)}
	for _, m := range r.Media {
		for _, t := range m.Tracks {
			tr := Track{Disc: m.Position, Number: t.Position, Title: t.Title, Artist: creditName(t.ArtistCredit), LengthMs: t.Length}
			if tr.Artist == "" {
				tr.Artist = d.Artist
			}
			d.Tracks = append(d.Tracks, tr)
		}
	}
	return d, nil
}

func topGenre(lists ...[]mbTag) string {
	for _, l := range lists {
		best := mbTag{}
		for _, g := range l {
			if g.Count > best.Count || (g.Count == best.Count && best.Name == "") {
				best = g
			}
		}
		if best.Name != "" {
			return best.Name
		}
	}
	return ""
}

func validMBID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'):
		default:
			return false
		}
	}
	return true
}

// FetchCover downloads the front cover (500px) of a release, falling back to its release group.
// It returns nil, nil when there is none.
func FetchCover(ctx context.Context, releaseID, groupID string) ([]byte, error) {
	try := func(kind, id string) ([]byte, error) {
		if !validMBID(id) {
			return nil, nil
		}
		b, code, err := get(ctx, CAABase+"/"+kind+"/"+id+"/front-500", false)
		if err != nil {
			return nil, fmt.Errorf("Cover Art Archive に接続できません: %w", err)
		}
		if code == http.StatusNotFound {
			return nil, nil
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("Cover Art Archive: HTTP %d", code)
		}
		return b, nil
	}
	b, err := try("release", releaseID)
	if b != nil || err != nil {
		return b, err
	}
	return try("release-group", groupID)
}

// ThumbURL is a small cover for search results (the UI loads it directly; may 404).
func ThumbURL(releaseID string) string {
	if !validMBID(releaseID) {
		return ""
	}
	return CAABase + "/release/" + releaseID + "/front-250"
}
