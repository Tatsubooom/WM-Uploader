package source

import (
	"encoding/json"
	"testing"
)

func TestVideoRenderers(t *testing.T) {
	const resp = `{"contents":{"twoColumnSearchResultsRenderer":{"primaryContents":{"sectionListRenderer":{"contents":[
	 {"itemSectionRenderer":{"contents":[
	  {"videoRenderer":{"videoId":"abc","title":{"runs":[{"text":"Song "},{"text":"A"}]},"ownerText":{"runs":[{"text":"Ch"}]},
	   "lengthText":{"simpleText":"1:02:03"},"thumbnail":{"thumbnails":[{"url":"s","width":168},{"url":"m","width":360},{"url":"l","width":720}]}}},
	  {"shelfRenderer":{"content":{"videoRenderer":{"videoId":"live1","title":{"simpleText":"Live"},"longBylineText":{"runs":[{"text":"L"}]}}}}}
	 ]}}]}}}}}`
	var root any
	if err := json.Unmarshal([]byte(resp), &root); err != nil {
		t.Fatal(err)
	}
	var got []Item
	walkVideoRenderers(root, func(v map[string]any) {
		if it, ok := videoItem(v); ok {
			got = append(got, it)
		}
	})
	if len(got) != 2 {
		t.Fatalf("got %d items: %+v", len(got), got)
	}
	a := got[0]
	if a.ID != "abc" || a.Title != "Song A" || a.Channel != "Ch" || a.Duration != 3723 || a.Thumbnail != "m" || a.Live || a.URL == "" {
		t.Errorf("item = %+v", a)
	}
	if b := got[1]; !b.Live || b.Channel != "L" {
		t.Errorf("live item = %+v", b)
	}
}
