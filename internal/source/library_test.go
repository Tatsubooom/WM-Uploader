package source

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNicoVideoPage(t *testing.T) {
	// shape of nvapi mylist / likes / watch-later responses (2026-12, trimmed)
	const body = `{"meta":{"status":200},"data":{"mylist":{"id":1,"name":"x","hasNext":true,"items":[
	  {"itemId":1,"watchId":"sm1","video":{"id":"sm1","title":"First","duration":164,
	    "thumbnail":{"url":"https://t/1","middleUrl":"https://t/1.M","listingUrl":"https://t/1.M"},
	    "owner":{"name":"Someone"}}},
	  {"itemId":2,"watchId":"sm2","video":{"id":"sm2","title":"Second","duration":60,"thumbnail":{"url":"https://t/2"},"owner":null}},
	  {"itemId":3,"watchId":"sm3","video":{"id":"sm3","title":"","duration":1}}
	]}}}`
	var root any
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		t.Fatal(err)
	}
	p := nicoVideoPage(root)
	if !p.More || len(p.Items) != 2 {
		t.Fatalf("page = %+v", p)
	}
	a := p.Items[0]
	if a.ID != "sm1" || a.Title != "First" || a.Duration != 164 || a.Channel != "Someone" || a.Thumbnail != "https://t/1.M" ||
		a.URL != "https://www.nicovideo.jp/watch/sm1" || a.Site != SiteNiconico || a.Kind != "" {
		t.Errorf("item = %+v", a)
	}
	if p.Items[1].ID != "sm2" || p.Items[1].Thumbnail != "https://t/2" {
		t.Errorf("second = %+v", p.Items[1])
	}
}

func TestReadNetscapeCookies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.txt")
	os.WriteFile(path, []byte("# Netscape HTTP Cookie File\n"+
		".nicovideo.jp\tTRUE\t/\tTRUE\t0\tuser_session\tabc\n"+
		"#HttpOnly_.account.nicovideo.jp\tTRUE\t/\tTRUE\t0\tnicosid\tdef\n"+
		".youtube.com\tTRUE\t/\tTRUE\t0\tSID\tnope\n"+
		"evilnicovideo.jp\tFALSE\t/\tTRUE\t0\tx\tnope\n"), 0o600)
	cs, err := readNetscapeCookies(path, "nicovideo.jp")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 2 || cs[0].Name != "user_session" || cs[1].Name != "nicosid" || !hasCookie(cs, "user_session") {
		t.Errorf("cookies = %+v", cs)
	}
}

func TestPlaylistEntry(t *testing.T) {
	if !isPlaylistEntry(flatEntry{URL: "https://www.youtube.com/playlist?list=PLx"}) {
		t.Error("playlist not recognised")
	}
	if isPlaylistEntry(flatEntry{URL: "https://www.youtube.com/watch?v=a&list=PLx"}) || isPlaylistEntry(flatEntry{ID: "abc"}) {
		t.Error("video taken for a playlist")
	}
}

func TestLibraryNeedsLogin(t *testing.T) {
	y := &YtDlp{Path: "yt-dlp"} // not logged in
	if _, err := y.Library(context.Background(), LibYouTubeLiked, 1); !errors.Is(err, ErrNoLogin) {
		t.Errorf("err = %v", err)
	}
}

// A mylist one endpoint refuses (400) is read from the other; the API's error code is shown when
// every endpoint refuses.
func TestNicoMylistFallback(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if c, err := r.Cookie("user_session"); err != nil || c.Value != "s" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/v2/mylists/7":
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"meta":{"status":400,"errorCode":"INVALID_PARAMETER"}}`))
		case r.URL.Path == "/v1/users/me/mylists/7":
			w.Write([]byte(`{"data":{"mylist":{"hasNext":false,"items":[{"video":{"id":"sm9","title":"T"}}]}}}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"meta":{"status":400,"errorCode":"INVALID_PARAMETER"}}`))
		}
	}))
	defer srv.Close()
	old := nvapi
	nvapi = srv.URL + "/"
	defer func() { nvapi = old; ForgetLogin() }()
	nicoJar.Lock()
	nicoJar.at, nicoJar.cookies = time.Now(), []*http.Cookie{{Name: "user_session", Value: "s"}}
	nicoJar.Unlock()

	y := &YtDlp{Path: "yt-dlp", Login: true}
	p, err := y.Library(context.Background(), "niconico:mylist:7", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.Items[0].ID != "sm9" || len(paths) != 2 {
		t.Errorf("items %+v, paths %v", p.Items, paths)
	}
	_, err = y.Library(context.Background(), LibNicoWatchLater, 1)
	if err == nil || !strings.Contains(err.Error(), "INVALID_PARAMETER") {
		t.Errorf("err = %v", err)
	}
}
