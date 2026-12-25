package source

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The user's own lists (liked videos, watch later, playlists / mylists), read with the login of a
// browser: yt-dlp --cookies-from-browser. YouTube lists are read by yt-dlp; niconico lists come from
// the API the niconico web pages use (nvapi), with the browser's niconico cookies, because yt-dlp
// cannot read the liked videos. The app never sees a password; cookies stay in memory.

// Library list names. A playlist / mylist found in a list is opened with "youtube:playlist:<id>" /
// "niconico:mylist:<id>" (Item.Kind "list", Item.ID).
const (
	LibYouTubeLiked      = "youtube:liked"
	LibYouTubeWatchLater = "youtube:watchlater"
	LibYouTubePlaylists  = "youtube:playlists"
	LibNicoLikes         = "niconico:likes"
	LibNicoWatchLater    = "niconico:watchlater"
	LibNicoMylists       = "niconico:mylists"
)

// LibraryPageSize is the number of entries read at once.
const LibraryPageSize = 100

// ErrNoLogin is returned when the user has not logged in (YtDlp.Login).
var ErrNoLogin = errors.New("ログインしてください")

// LibraryPage is one page of a list. More tells whether there is a next page.
type LibraryPage struct {
	Items []Item `json:"items"`
	More  bool   `json:"more"`
}

// Library reads page (1-based) of one of the user's lists.
func (y *YtDlp) Library(ctx context.Context, list string, page int) (*LibraryPage, error) {
	if !y.Login {
		return nil, ErrNoLogin
	}
	if page < 1 {
		page = 1
	}
	switch {
	case list == LibYouTubeLiked:
		return y.youtubeList(ctx, "https://www.youtube.com/playlist?list=LL", page)
	case list == LibYouTubeWatchLater:
		return y.youtubeList(ctx, "https://www.youtube.com/playlist?list=WL", page)
	case list == LibYouTubePlaylists:
		return y.youtubeList(ctx, "https://www.youtube.com/feed/playlists", page)
	case strings.HasPrefix(list, "youtube:playlist:"):
		return y.youtubeList(ctx, "https://www.youtube.com/playlist?list="+strings.TrimPrefix(list, "youtube:playlist:"), page)
	case list == LibNicoLikes:
		// GET v1/users/me/likes (as yt-dlp's niconico:history); ".../likes/items" is for adding a like
		return y.nicoVideos(ctx, fmt.Sprintf("v1/users/me/likes?pageSize=%d&page=%d", LibraryPageSize, page))
	case list == LibNicoWatchLater:
		return y.nicoVideos(ctx,
			fmt.Sprintf("v1/users/me/watch-later?sortKey=addedAt&sortOrder=desc&pageSize=%d&page=%d", LibraryPageSize, page),
			fmt.Sprintf("v1/users/me/watch-later?pageSize=25&page=%d", page))
	case list == LibNicoMylists:
		return y.nicoMylists(ctx)
	case strings.HasPrefix(list, "niconico:mylist:"):
		id := strings.TrimPrefix(list, "niconico:mylist:")
		if _, err := strconv.Atoi(id); err != nil {
			return nil, fmt.Errorf("マイリストの ID が正しくありません: %s", id)
		}
		// v2/mylists (as yt-dlp's niconico:playlist; with the login it reads the owner's private
		// mylists too), then the owner's endpoint
		return y.nicoVideos(ctx,
			fmt.Sprintf("v2/mylists/%s?pageSize=%d&page=%d", id, LibraryPageSize, page),
			fmt.Sprintf("v1/users/me/mylists/%s?pageSize=%d&page=%d", id, LibraryPageSize, page))
	}
	return nil, fmt.Errorf("知らないリストです: %s", list)
}

// MyLists returns everything the user can open on site ("youtube" / "niconico") as lists
// (Item.Kind "list", Item.ID the list name for Library): liked videos, watch later, then every
// playlist / mylist. It fails when Firefox is not logged in to the site.
func (y *YtDlp) MyLists(ctx context.Context, site string) ([]Item, error) {
	if !y.Login {
		return nil, ErrNoLogin
	}
	fixed := func(id, title string) Item {
		return Item{ID: id, Kind: "list", Site: site, Title: title}
	}
	var out []Item
	switch site {
	case SiteYouTube:
		out = []Item{fixed(LibYouTubeLiked, "高く評価した動画"), fixed(LibYouTubeWatchLater, "後で見る")}
		for page := 1; page <= 5; page++ {
			p, err := y.youtubeList(ctx, "https://www.youtube.com/feed/playlists", page)
			if err != nil {
				return nil, youtubeLoginHint(err)
			}
			for _, it := range p.Items {
				if it.Kind == "list" && it.ID != "LL" && it.ID != "WL" {
					it.ID = "youtube:playlist:" + it.ID
					out = append(out, it)
				}
			}
			if !p.More {
				break
			}
		}
	case SiteNiconico:
		p, err := y.nicoMylists(ctx)
		if err != nil {
			return nil, err
		}
		out = []Item{fixed(LibNicoLikes, "いいね！"), fixed(LibNicoWatchLater, "あとで見る")}
		for _, it := range p.Items {
			it.ID = "niconico:mylist:" + it.ID
			out = append(out, it)
		}
	default:
		return nil, fmt.Errorf("%s のリストは読めません", site)
	}
	return out, nil
}

// ForgetLogin drops the niconico login kept in memory (logging out).
func ForgetLogin() {
	nicoJar.Lock()
	nicoJar.at, nicoJar.cookies = time.Time{}, nil
	nicoJar.Unlock()
}

// youtubeList reads one page of a YouTube list with yt-dlp (with the browser's login).
func (y *YtDlp) youtubeList(ctx context.Context, url string, page int) (*LibraryPage, error) {
	first := (page-1)*LibraryPageSize + 1
	// one more than a page tells whether there is a next one
	out, err := y.run(ctx, "--flat-playlist", "-J", "--no-warnings",
		"-I", fmt.Sprintf("%d:%d", first, first+LibraryPageSize), "--", url)
	if err != nil {
		return nil, youtubeLoginHint(err)
	}
	var r flatResult
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("yt-dlp の出力を読めませんでした: %w", err)
	}
	p := &LibraryPage{Items: []Item{}}
	for _, e := range r.Entries {
		if e.ID == "" && e.URL == "" {
			continue
		}
		it := e.item()
		it.Count = 1
		if isPlaylistEntry(e) {
			it.Kind, it.Site = "list", SiteYouTube
		} else if it.Site == "" {
			it.Site = SiteYouTube
		}
		p.Items = append(p.Items, it)
	}
	if len(p.Items) > LibraryPageSize {
		p.Items, p.More = p.Items[:LibraryPageSize], true
	}
	return p, nil
}

// isPlaylistEntry tells a playlist in a list of playlists from a video.
func isPlaylistEntry(e flatEntry) bool {
	u := e.URL
	if u == "" {
		u = e.WebpageURL
	}
	return strings.Contains(u, "list=") && !strings.Contains(u, "watch?")
}

func youtubeLoginHint(err error) error {
	s := err.Error()
	if strings.Contains(s, "does not exist") || strings.Contains(s, "Sign in") || strings.Contains(s, "login") ||
		strings.Contains(s, "private") {
		return fmt.Errorf("Firefox で YouTube にログインしてください（%s）", s)
	}
	return err
}

// ---- niconico ----

var nvapi = "https://nvapi.nicovideo.jp/" // a var for tests

// nicoJar holds the niconico cookies read from a browser, for a while.
var nicoJar struct {
	sync.Mutex
	at      time.Time
	cookies []*http.Cookie
}

// nicoCookies returns the niconico cookies of the chosen browser. yt-dlp reads the browser's cookie
// store (it knows how each browser keeps it) and writes them to a temporary file, which is read
// and deleted at once; only the nicovideo.jp cookies are kept, in memory.
func (y *YtDlp) nicoCookies(ctx context.Context, fresh bool) ([]*http.Cookie, error) {
	nicoJar.Lock()
	defer nicoJar.Unlock()
	if !fresh && time.Since(nicoJar.at) < 30*time.Minute && nicoJar.cookies != nil {
		return nicoJar.cookies, nil
	}
	noLogin := func(detail string) error {
		msg := "Firefox でニコニコ動画にログインしてください"
		if detail != "" {
			msg += "（" + cookieHint(detail) + "）"
		}
		return errors.New(msg)
	}
	f, err := os.CreateTemp("", "wmu-cookies-*.txt")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	// yt-dlp first loads the file given with --cookies and refuses one without this header
	_, err = f.WriteString("# Netscape HTTP Cookie File\n")
	f.Close()
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	defer os.Remove(path)
	// any page will do: yt-dlp saves the cookie jar when it ends, even when the page is not a video
	var stderr strings.Builder
	cmd := y.command(ctx, "--cookies", path, "--skip-download", "--no-warnings", "--flat-playlist",
		"--", "https://www.nicovideo.jp/robots.txt")
	cmd.Stderr = &stderr
	cmd.Run()
	cs, err := readNetscapeCookies(path, "nicovideo.jp")
	if err != nil {
		return nil, err
	}
	if !hasCookie(cs, "user_session") {
		if l := lastLine(stderr.String(), errors.New("")); strings.Contains(l, "ERROR") {
			return nil, noLogin(l)
		}
		return nil, noLogin("")
	}
	nicoJar.at, nicoJar.cookies = time.Now(), cs
	return cs, nil
}

func hasCookie(cs []*http.Cookie, name string) bool {
	for _, c := range cs {
		if c.Name == name && c.Value != "" {
			return true
		}
	}
	return false
}

// readNetscapeCookies reads the cookies of domain (and its subdomains) from a cookies.txt file.
func readNetscapeCookies(path, domain string) ([]*http.Cookie, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cs []*http.Cookie
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimPrefix(sc.Text(), "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fs := strings.Split(line, "\t")
		if len(fs) < 7 {
			continue
		}
		d := strings.TrimPrefix(fs[0], ".")
		if d != domain && !strings.HasSuffix(d, "."+domain) {
			continue
		}
		cs = append(cs, &http.Cookie{Name: fs[5], Value: fs[6]})
	}
	return cs, sc.Err()
}

// nicoGet calls nvapi with the niconico login and decodes the response. A refused login reads the
// cookies from the browser again once (the session may have changed since).
func (y *YtDlp) nicoGet(ctx context.Context, path string) (any, error) {
	for try := 0; ; try++ {
		cs, err := y.nicoCookies(ctx, try > 0)
		if err != nil {
			return nil, err
		}
		ctx2, cancel := context.WithTimeout(ctx, 20*time.Second)
		req, err := http.NewRequestWithContext(ctx2, http.MethodGet, nvapi+path, nil)
		if err != nil {
			cancel()
			return nil, err
		}
		req.Header.Set("X-Frontend-Id", "6")
		req.Header.Set("X-Frontend-Version", "0")
		req.Header.Set("X-Niconico-Language", "ja-jp")
		for _, c := range cs {
			req.AddCookie(c)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			return nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		var root any
		derr := json.Unmarshal(body, &root)
		cancel()
		switch {
		case res.StatusCode == http.StatusUnauthorized && try == 0:
			continue
		case res.StatusCode == http.StatusUnauthorized:
			return nil, errors.New("ニコニコ動画にログインできませんでした。Firefox でログインし直してください")
		case res.StatusCode != http.StatusOK:
			return nil, &nicoError{status: res.StatusCode, code: nicoErrorCode(root)}
		case derr != nil:
			return nil, derr
		}
		return root, nil
	}
}

// nicoError is a refused nvapi call; code is the API's meta.errorCode.
type nicoError struct {
	status int
	code   string
}

func (e *nicoError) Error() string {
	if e.code != "" {
		return fmt.Sprintf("ニコニコ動画: HTTP %d（%s）", e.status, e.code)
	}
	return fmt.Sprintf("ニコニコ動画: HTTP %d", e.status)
}

func nicoErrorCode(root any) string {
	m, _ := root.(map[string]any)
	meta, _ := m["meta"].(map[string]any)
	c, _ := meta["errorCode"].(string)
	return c
}

// nicoVideos reads a page of liked videos, watch later or a mylist: every {"video": {...}} in
// the response, in order. When the API refuses a request (400 / 404), the next path is tried.
func (y *YtDlp) nicoVideos(ctx context.Context, paths ...string) (*LibraryPage, error) {
	var err error
	var errs []string
	for _, p := range paths {
		var root any
		if root, err = y.nicoGet(ctx, p); err == nil {
			return nicoVideoPage(root), nil
		}
		var ne *nicoError
		if !errors.As(err, &ne) || (ne.status != http.StatusBadRequest && ne.status != http.StatusNotFound) {
			return nil, err
		}
		errs = append(errs, err.Error())
	}
	return nil, errors.New(errs[len(errs)-1])
}

func nicoVideoPage(root any) *LibraryPage {
	p := &LibraryPage{Items: []Item{}}
	seen := map[string]bool{}
	walkJSON(root, func(m map[string]any) {
		if b, ok := m["hasNext"].(bool); ok && b {
			p.More = true
		}
		v, ok := m["video"].(map[string]any)
		if !ok {
			return
		}
		id, _ := v["id"].(string)
		title, _ := v["title"].(string)
		if id == "" || title == "" || seen[id] {
			return
		}
		seen[id] = true
		it := Item{ID: id, URL: VideoURL(id), Site: SiteNiconico, Title: title, Count: 1}
		if d, ok := v["duration"].(float64); ok {
			it.Duration = int(d)
		}
		if o, ok := v["owner"].(map[string]any); ok {
			it.Channel, _ = o["name"].(string)
		}
		if th, ok := v["thumbnail"].(map[string]any); ok {
			for _, k := range []string{"listingUrl", "middleUrl", "url"} {
				if u, _ := th[k].(string); u != "" {
					it.Thumbnail = u
					break
				}
			}
		}
		p.Items = append(p.Items, it)
	})
	return p
}

// nicoMylists lists the user's mylists (each opened with "niconico:mylist:<id>").
func (y *YtDlp) nicoMylists(ctx context.Context) (*LibraryPage, error) {
	root, err := y.nicoGet(ctx, "v1/users/me/mylists")
	if err != nil {
		return nil, err
	}
	p := &LibraryPage{Items: []Item{}}
	data, _ := root.(map[string]any)["data"].(map[string]any)
	ls, _ := data["mylists"].([]any)
	for _, x := range ls {
		m, _ := x.(map[string]any)
		id := ""
		switch v := m["id"].(type) {
		case float64:
			id = strconv.FormatInt(int64(v), 10)
		case string:
			id = v
		}
		name, _ := m["name"].(string)
		if id == "" {
			continue
		}
		it := Item{ID: id, Kind: "list", Site: SiteNiconico, Title: name, URL: "https://www.nicovideo.jp/my/mylist/" + id}
		if n, ok := m["itemsCount"].(float64); ok {
			it.Count = int(n)
		}
		// the first video's thumbnail stands for the mylist
		if ss, ok := m["sampleItems"].([]any); ok && len(ss) > 0 {
			if pg := nicoVideoPage(map[string]any{"items": ss[:1]}); len(pg.Items) > 0 {
				it.Thumbnail = pg.Items[0].Thumbnail
			}
		}
		p.Items = append(p.Items, it)
	}
	return p, nil
}

// walkJSON calls f for every object, depth first, in document order.
func walkJSON(x any, f func(map[string]any)) {
	switch v := x.(type) {
	case map[string]any:
		f(v)
		for _, c := range v {
			walkJSON(c, f)
		}
	case []any:
		for _, c := range v {
			walkJSON(c, f)
		}
	}
}
