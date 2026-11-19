package meta

import (
	"context"
	"errors"
	"net/url"
	"regexp"
)

var discIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{28}$`)

// LookupDisc finds the releases of an audio CD by its MusicBrainz disc ID. toc (see cd.TOC) is
// optional; with it MusicBrainz also returns releases whose TOC is close when the ID is unknown.
// Use GetRelease for the track list.
func LookupDisc(ctx context.Context, discID, toc string) ([]Release, error) {
	if !discIDRe.MatchString(discID) {
		return nil, errors.New("ディスク ID が不正です")
	}
	q := url.Values{"inc": {"artist-credits release-groups"}}
	if toc != "" {
		q.Set("toc", toc)
	}
	var res struct {
		Releases []mbRelease `json:"releases"`
	}
	if err := getJSON(ctx, "/discid/"+discID, q, &res); err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(res.Releases))
	for i := range res.Releases {
		out = append(out, res.Releases[i].summary())
	}
	return out, nil
}
