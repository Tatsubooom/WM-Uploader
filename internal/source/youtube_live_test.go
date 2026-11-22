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
