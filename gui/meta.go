package main

import (
	"errors"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/meta"
)

// ReleaseResult is a MusicBrainz search result with a thumbnail URL for the list.
type ReleaseResult struct {
	meta.Release
	Thumb string `json:"thumb"`
}

// SearchReleases searches MusicBrainz for an album. tracks (> 0) ranks releases with that many tracks first.
func (a *App) SearchReleases(album, artist string, tracks int) ([]ReleaseResult, error) {
	rs, err := meta.SearchReleases(a.ctx, album, artist, tracks, 20)
	if err != nil {
		return nil, err
	}
	out := []ReleaseResult{}
	for _, r := range rs {
		out = append(out, ReleaseResult{Release: r, Thumb: meta.ThumbURL(r.ID)})
	}
	return out, nil
}

// LocalTrack is what the UI knows about a queued track, for matching.
type LocalTrack struct {
	Title      string `json:"title"`
	DurationMs int    `json:"durationMs"`
	TrackNo    int    `json:"trackNo"`
}

// ReleaseMatch is a release's track list matched to the queued tracks.
type ReleaseMatch struct {
	Release meta.ReleaseDetail `json:"release"`
	// Match[i] is the index in Release.Tracks of queued track i, or -1.
	Match []int `json:"match"`
	// Artist is the release artist when it fits the player's 12-column limit, otherwise "".
	Artist      string `json:"artist"`
	ArtistWidth int    `json:"artistWidth"`
}

// MatchRelease loads a release and matches its tracks to the queued ones.
func (a *App) MatchRelease(id string, local []LocalTrack) (*ReleaseMatch, error) {
	d, err := meta.GetRelease(a.ctx, id)
	if err != nil {
		return nil, err
	}
	ls := make([]meta.Local, len(local))
	for i, l := range local {
		ls[i] = meta.Local{Title: l.Title, DurationMs: l.DurationMs, TrackNo: l.TrackNo}
	}
	m := &ReleaseMatch{Release: *d, Match: meta.Match(ls, d.Tracks)}
	if name, err := core.NormalizeArtistMax(d.Artist, a.profile().ArtistMaxCols); err == nil && !strings.EqualFold(name, "Various Artists") {
		m.Artist = name
	}
	m.ArtistWidth = core.DisplayWidth(m.Artist)
	return m, nil
}

// SetCoverFromRelease downloads a release's front cover from the Cover Art Archive and makes
// it the cover of queue item / album key itemID. Returns the preview.
func (a *App) SetCoverFromRelease(itemID, releaseID, groupID string) (string, error) {
	b, err := meta.FetchCover(a.ctx, releaseID, groupID)
	if err != nil {
		return "", err
	}
	if b == nil {
		return "", errors.New("このリリースのジャケットは Cover Art Archive にありません")
	}
	pv := preview(b)
	if pv == "" {
		return "", errors.New("ジャケットを画像として読み込めませんでした")
	}
	a.mu.Lock()
	a.covers[itemID] = b
	delete(a.origs, itemID)
	a.mu.Unlock()
	return pv, nil
}
