package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SearchYouTube searches YouTube videos with the endpoint the YouTube web page itself uses
// (youtubei/v1/search). It answers in about a second, while yt-dlp needs several seconds to
// start and search. Search returns to yt-dlp when this fails or finds nothing.
func SearchYouTube(ctx context.Context, q string, n int) ([]Item, error) {
	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName": "WEB", "clientVersion": "2.20250101.00.00", "hl": "ja", "gl": "JP",
		}},
		"query":  q,
		"params": "EgIQAQ==", // type: video
	})
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://www.youtube.com/youtubei/v1/search?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube の検索: HTTP %d", res.StatusCode)
	}
	var root any
	if err := json.NewDecoder(res.Body).Decode(&root); err != nil {
		return nil, err
	}
	var items []Item
	walkVideoRenderers(root, func(v map[string]any) {
		if len(items) < n {
			if it, ok := videoItem(v); ok {
				items = append(items, it)
			}
		}
	})
	return items, nil
}

// walkVideoRenderers calls f for every "videoRenderer" object in the response, in order.
func walkVideoRenderers(x any, f func(map[string]any)) {
	switch v := x.(type) {
	case map[string]any:
		if r, ok := v["videoRenderer"].(map[string]any); ok {
			f(r)
		}
		for k, c := range v {
			if k != "videoRenderer" {
				walkVideoRenderers(c, f)
			}
		}
	case []any:
		for _, c := range v {
			walkVideoRenderers(c, f)
		}
	}
}

func videoItem(v map[string]any) (Item, bool) {
	id, _ := v["videoId"].(string)
	if id == "" {
		return Item{}, false
	}
	it := Item{ID: id, URL: VideoURL(id), Site: SiteYouTube, Title: runsText(v["title"]), Channel: runsText(v["ownerText"])}
	if it.Channel == "" {
		it.Channel = runsText(v["longBylineText"])
	}
	// live streams and premieres have no length
	it.Duration = parseClock(runsText(v["lengthText"]))
	it.Live = it.Duration == 0
	best := 0
	if th, ok := v["thumbnail"].(map[string]any); ok {
		ts, _ := th["thumbnails"].([]any)
		for _, t := range ts {
			m, _ := t.(map[string]any)
			u, _ := m["url"].(string)
			w, _ := m["width"].(float64)
			if u != "" && (it.Thumbnail == "" || (int(w) >= 320 && (best < 320 || int(w) < best))) {
				it.Thumbnail, best = u, int(w)
			}
		}
	}
	it.Count = 1
	return it, it.Title != ""
}

// runsText returns the text of {"simpleText": ...} or {"runs": [{"text": ...}, ...]}.
func runsText(x any) string {
	m, _ := x.(map[string]any)
	if m == nil {
		return ""
	}
	if s, ok := m["simpleText"].(string); ok {
		return s
	}
	var b strings.Builder
	rs, _ := m["runs"].([]any)
	for _, r := range rs {
		if rm, ok := r.(map[string]any); ok {
			s, _ := rm["text"].(string)
			b.WriteString(s)
		}
	}
	return b.String()
}

// parseClock turns "1:02:03" / "4:05" into seconds (0 if not a clock).
func parseClock(s string) int {
	if s == "" {
		return 0
	}
	sec := 0
	for _, p := range strings.Split(s, ":") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		sec = sec*60 + n
	}
	return sec
}
