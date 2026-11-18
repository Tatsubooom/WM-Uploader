package source

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
)

// niconico's official search API (スナップショット検索API v2). yt-dlp's nicosearch returns
// nothing since the 2024 site renewal, so words are searched here and only downloads use yt-dlp.
const nicoSearchURL = "https://snapshot.search.nicovideo.jp/api/v2/snapshot/video/contents/search"

// appName is sent as the API's required _context / User-Agent (a generic name, no user data).
const appName = "WM-Uploader"

// SearchNiconico returns up to n niconico videos matching words, most viewed first.
func SearchNiconico(ctx context.Context, words string, n int) ([]Item, error) {
	if n <= 0 || n > 100 {
		n = 20
	}
	v := url.Values{
		"q":        {words},
		"targets":  {"title,tags"},
		"fields":   {"contentId,title,lengthSeconds,thumbnailUrl"},
		"_sort":    {"-viewCounter"},
		"_limit":   {strconv.Itoa(n)},
		"_context": {appName},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nicoSearchURL+"?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", appName)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ニコニコ動画の検索: %w", err)
	}
	defer res.Body.Close()
	var r struct {
		Meta struct {
			Status       int    `json:"status"`
			ErrorMessage string `json:"errorMessage"`
		} `json:"meta"`
		Data []struct {
			ContentID     string `json:"contentId"`
			Title         string `json:"title"`
			LengthSeconds int    `json:"lengthSeconds"`
			ThumbnailURL  string `json:"thumbnailUrl"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("ニコニコ動画の検索結果を読めませんでした (HTTP %d): %w", res.StatusCode, err)
	}
	if r.Meta.Status != 200 {
		return nil, fmt.Errorf("ニコニコ動画の検索に失敗しました (%d): %s", r.Meta.Status, r.Meta.ErrorMessage)
	}
	items := []Item{}
	for _, d := range r.Data {
		items = append(items, Item{
			ID: d.ContentID, URL: "https://www.nicovideo.jp/watch/" + d.ContentID,
			// titles come HTML-escaped, sometimes twice ("&amp;#039;")
			Title:    html.UnescapeString(html.UnescapeString(d.Title)),
			Duration: d.LengthSeconds, Thumbnail: d.ThumbnailURL, Site: SiteNiconico,
		})
	}
	return items, nil
}
