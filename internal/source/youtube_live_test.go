//go:build live

package source

import (
	"context"
	"testing"
	"time"
)

func TestSearchYouTubeLive(t *testing.T) {
	start := time.Now()
	items, err := SearchYouTube(context.Background(), "YOASOBI", 20)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d items in %v", len(items), time.Since(start))
	if len(items) < 5 {
		t.Fatalf("only %d items", len(items))
	}
	for _, it := range items[:3] {
		t.Logf("%s | %s | %ds | %s", it.Title, it.Channel, it.Duration, it.Thumbnail)
	}
}

// Paging and playlist entries of youtubeList on public lists (the user's own lists need a login).
func TestYouTubeListLive(t *testing.T) {
	y, err := Find()
	if err != nil {
		t.Skip(err)
	}
	ctx := context.Background()
	p, err := y.youtubeList(ctx, "https://www.youtube.com/@YouTube/playlists", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) == 0 || p.Items[0].Kind != "list" || p.Items[0].ID == "" {
		t.Fatalf("playlists: %+v", p.Items[:min(2, len(p.Items))])
	}
	t.Logf("%d playlists, more=%v, first %q (%s)", len(p.Items), p.More, p.Items[0].Title, p.Items[0].ID)
	v, err := y.youtubeList(ctx, "https://www.youtube.com/playlist?list="+p.Items[0].ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Items) == 0 || v.Items[0].Kind != "" || v.Items[0].Site != SiteYouTube {
		t.Fatalf("videos: %+v", v.Items[:min(2, len(v.Items))])
	}
	t.Logf("%d videos, more=%v, first %q", len(v.Items), v.More, v.Items[0].Title)
}
