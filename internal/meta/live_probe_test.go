//go:build live

package meta

import (
	"context"
	"testing"
)

func TestLive(t *testing.T) {
	rs, err := SearchReleases(context.Background(), "Abbey Road", "The Beatles", 17, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		t.Logf("%+v", r)
	}
	d, err := GetRelease(context.Background(), rs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("genre=%q tracks=%d first=%+v", d.Genre, len(d.Tracks), d.Tracks[0])
	b, err := FetchCover(context.Background(), d.ID, d.ReleaseGroupID)
	t.Logf("cover %d bytes err=%v", len(b), err)
}

func TestLiveDisc(t *testing.T) {
	rs, err := LookupDisc(context.Background(), "I5l9cCSFccLKFEKS.7wqSZAorPU-", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs[:min(3, len(rs))] {
		t.Logf("%+v", r)
	}
}
