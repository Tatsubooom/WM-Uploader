// Package source finds and downloads music with a user-installed yt-dlp.
// yt-dlp is not bundled; it is looked up on PATH (see docs/design.md §6.2).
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
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Tatsubooom/WM-Uploader/internal/artwork"
)

// ErrNotInstalled is returned when yt-dlp cannot be found.
var ErrNotInstalled = errors.New("yt-dlp が見つかりません（winget install yt-dlp.yt-dlp で導入してください）")

// YtDlp runs the yt-dlp executable at Path.
type YtDlp struct {
	Path string
	// Login makes yt-dlp use the login of Firefox (--cookies-from-browser firefox): the user's own
	// lists and posts on X that need a login. Only Firefox: the Chromium browsers' cookies cannot
	// be read by other programs on Windows (locked while the browser runs, and since Chrome 127
	// encrypted for the browser only; 2026-12-26).
	Login bool
}

// cookieHint explains yt-dlp's errors about reading Firefox's cookies.
func cookieHint(msg string) string {
	if strings.Contains(msg, "could not find firefox cookies database") || strings.Contains(msg, "firefox") && strings.Contains(msg, "cookies") {
		return "Firefox のログイン情報を読めませんでした（" + msg + "）"
	}
	return msg
}

// Find looks up yt-dlp on PATH.
func Find() (*YtDlp, error) {
	p, err := exec.LookPath("yt-dlp")
	if err != nil {
		return nil, ErrNotInstalled
	}
	return &YtDlp{Path: p}, nil
}

// Version returns the yt-dlp version string.
func (y *YtDlp) Version(ctx context.Context) (string, error) {
	out, err := y.command(ctx, "--version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Item is one search result or playlist entry.
type Item struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Title     string `json:"title"`
	Channel   string `json:"channel"`
	Duration  int    `json:"duration"` // seconds, 0 if unknown
	Thumbnail string `json:"thumbnail"`
	Live      bool   `json:"live"`  // live streams cannot be downloaded
	Site      string `json:"site"`  // "youtube", "niconico", "x", or the yt-dlp extractor name
	Count     int    `json:"count"` // number of files the URL gives (several videos in one X post); videos in a list
	// Kind is "list" for a playlist / mylist in the user's lists (opened with Library, not
	// downloaded), "" for a video.
	Kind string `json:"kind"`
}

type flatEntry struct {
	ID         string  `json:"id"`
	IEKey      string  `json:"ie_key"`
	Extractor  string  `json:"extractor_key"`
	URL        string  `json:"url"`
	WebpageURL string  `json:"webpage_url"`
	Title      string  `json:"title"`
	Channel    string  `json:"channel"`
	Uploader   string  `json:"uploader"`
	Duration   float64 `json:"duration"`
	LiveStatus string  `json:"live_status"`
	Thumbnail  string  `json:"thumbnail"`
	Thumbnails []struct {
		URL   string `json:"url"`
		Width int    `json:"width"`
	} `json:"thumbnails"`
}

type flatResult struct {
	flatEntry
	Type    string      `json:"_type"`
	Entries []flatEntry `json:"entries"`
}

func (e flatEntry) item() Item {
	it := Item{ID: e.ID, URL: e.WebpageURL, Title: e.Title, Channel: e.Channel, Duration: int(e.Duration),
		Live: e.LiveStatus == "is_live" || e.LiveStatus == "is_upcoming"}
	if it.URL == "" {
		it.URL = e.URL
	}
	it.Site = siteOf(e.IEKey, e.Extractor, it.URL)
	if it.URL == "" && e.ID != "" {
		it.URL = VideoURL(e.ID)
	}
	if it.Channel == "" {
		it.Channel = e.Uploader
	}
	// the smallest thumbnail that is at least 320px wide keeps the result list light
	best := 0
	for _, t := range e.Thumbnails {
		if t.URL != "" && (it.Thumbnail == "" || (t.Width >= 320 && (best < 320 || t.Width < best))) {
			it.Thumbnail, best = t.URL, t.Width
		}
	}
	if it.Thumbnail == "" {
		it.Thumbnail = e.Thumbnail
	}
	return it
}

// IsURL reports whether q is a URL (a video or playlist) rather than search words.
func IsURL(q string) bool {
	q = strings.TrimSpace(q)
	return strings.HasPrefix(q, "http://") || strings.HasPrefix(q, "https://")
}

// Sites that can be searched with words. Any site yt-dlp supports (X, niconico mylists, ...) can be opened by URL.
const (
	SiteYouTube  = "youtube"
	SiteNiconico = "niconico"
	SiteX        = "x"
)

func siteOf(keys ...string) string {
	for _, k := range keys {
		k = strings.ToLower(k)
		switch {
		case k == "":
		case strings.HasPrefix(k, "youtube"), strings.Contains(k, "youtube.com/"), strings.Contains(k, "youtu.be/"):
			return SiteYouTube
		case strings.HasPrefix(k, "niconico"), strings.HasPrefix(k, "nicovideo"), strings.Contains(k, "nicovideo.jp/"), strings.Contains(k, "nico.ms/"):
			return SiteNiconico
		case strings.HasPrefix(k, "twitter"), strings.Contains(k, "x.com/"), strings.Contains(k, "twitter.com/"):
			return SiteX
		}
	}
	for _, k := range keys {
		if k != "" && !strings.Contains(k, "/") {
			return strings.ToLower(k)
		}
	}
	return ""
}

var nicoID = regexp.MustCompile(`^(sm|nm|so)\d+$`)

// VideoURL turns a bare video ID into a URL: sm/nm/so + digits is niconico, anything else YouTube.
func VideoURL(id string) string {
	if IsURL(id) {
		return id
	}
	if nicoID.MatchString(id) {
		return "https://www.nicovideo.jp/watch/" + id
	}
	return "https://www.youtube.com/watch?v=" + id
}

// Search returns up to n results for words on site (YouTube or niconico),
// or the entries of a video / playlist / post URL of any site yt-dlp supports.
func (y *YtDlp) Search(ctx context.Context, site, q string, n int) ([]Item, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, errors.New("検索語が空です")
	}
	if n <= 0 {
		n = 20
	}
	if !IsURL(q) {
		switch site {
		case SiteNiconico:
			return SearchNiconico(ctx, q, n)
		case SiteX:
			return nil, errors.New("X は検索できません。ポストの URL を入れてください")
		}
	}
	if !IsURL(q) && site != SiteX && site != SiteNiconico {
		if items, err := SearchYouTube(ctx, q, n); err == nil && len(items) > 0 {
			return items, nil
		}
		// fall back to yt-dlp (slower, but follows YouTube's changes)
	}
	target := q
	if !IsURL(q) {
		target = fmt.Sprintf("ytsearch%d:%s", n, q)
	}
	out, err := y.run(ctx, "--flat-playlist", "-J", "--no-warnings", "--", target)
	if err != nil {
		return nil, err
	}
	var r flatResult
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("yt-dlp の出力を読めませんでした: %w", err)
	}
	items := []Item{}
	if r.Type == "playlist" || r.Entries != nil {
		// entries sharing a URL (the videos of one X post) are downloaded together: show them once
		seen := map[string]int{}
		for _, e := range r.Entries {
			if e.ID == "" && e.URL == "" {
				continue
			}
			it := e.item()
			if i, ok := seen[it.URL]; ok {
				items[i].Count++
				items[i].Duration += it.Duration
				continue
			}
			it.Count = 1
			seen[it.URL] = len(items)
			items = append(items, it)
		}
	} else {
		it := r.flatEntry.item()
		it.Count = 1
		items = append(items, it)
	}
	return items, nil
}

// Info is the metadata yt-dlp wrote next to a download (<id>.info.json).
type Info struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Track       string    `json:"track"`
	Artist      string    `json:"artist"`
	Creator     string    `json:"creator"`
	Album       string    `json:"album"`
	Channel     string    `json:"channel"`
	Uploader    string    `json:"uploader"`
	ReleaseYear int       `json:"release_year"`
	Duration    float64   `json:"duration"`
	TrackNumber int       `json:"track_number"`
	Chapters    []Chapter `json:"chapters"`
	WebpageURL  string    `json:"webpage_url"`
	Extractor   string    `json:"extractor_key"`
	Thumbnails  []struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"thumbnails"`
}

// cleanThumbnail returns the URL of a plain thumbnail when the one yt-dlp saves has something
// drawn over it, or "". niconico: yt-dlp takes the largest, the "ogp" picture made for link
// previews (blurred background and a play button); "player" is the thumbnail itself.
func (in *Info) cleanThumbnail() string {
	if !strings.EqualFold(in.Extractor, "Niconico") {
		return ""
	}
	for _, id := range []string{"player", "largeUrl", "middleUrl", "url"} {
		for _, t := range in.Thumbnails {
			if t.ID == id && t.URL != "" {
				return t.URL
			}
		}
	}
	return ""
}

var (
	titleNoise = regexp.MustCompile(`(?i)\s*[\(\[【（『](official\s*(music\s*)?(video|audio|mv|lyric\s*video)|music\s*video|lyric\s*video|lyrics?|mv|pv|audio|full|hd|4k|公式|ミュージックビデオ|オリジナル)[^\)\]】）』]*[\)\]】）』]`)
	dashSep    = regexp.MustCompile(`\s+[-‐–—－]\s+`)
	// "... MV", "... (Live Film ver.)" are left alone except a bare trailing MV/PV/Official Video
	trailingNoise = regexp.MustCompile(`(?i)\s+(mv|pv|official\s*(music\s*)?video|music\s*video|lyric\s*video)$`)
	channelNoise  = regexp.MustCompile(`(?i)\s*(-\s*topic|official(\s*(youtube\s*)?channel)?|公式(チャンネル)?|channel|ch)$`)
	slashSep      = regexp.MustCompile(`\s+/\s+|\s*／\s*`)
)

// sameName reports whether a and b name the same artist (ignoring case, spaces and a "公式"/"Official"/"- Topic" suffix).
func sameName(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(channelNoise.ReplaceAllString(s, ""))
		return strings.Join(strings.Fields(s), "")
	}
	x, y := norm(a), norm(b)
	return x != "" && y != "" && (x == y || strings.Contains(y, x) || strings.Contains(x, y))
}

// splitTitle splits a video title into song title and artist. Without other hints
// "Artist - Title" (dash) and "Title / Artist" (slash, common on Japanese channels) are assumed;
// when one side is the channel name, that side is the artist.
func splitTitle(raw, channel string) (title, artist string) {
	t := strings.TrimSpace(titleNoise.ReplaceAllString(raw, ""))
	t = strings.TrimSpace(trailingNoise.ReplaceAllString(t, ""))
	for _, sep := range []struct {
		re          *regexp.Regexp
		artistFirst bool
	}{{dashSep, true}, {slashSep, false}} {
		loc := sep.re.FindStringIndex(t)
		if loc == nil {
			continue
		}
		l, r := strings.TrimSpace(t[:loc[0]]), strings.TrimSpace(t[loc[1]:])
		if l == "" || r == "" {
			continue
		}
		switch {
		case sameName(r, channel) && !sameName(l, channel):
			return l, r
		case sameName(l, channel):
			return r, l
		case sep.artistFirst:
			return r, l
		default:
			return l, r
		}
	}
	if t == "" {
		t = strings.TrimSpace(raw)
	}
	return t, ""
}

// SongTitle returns the best title for the track: the "track" field (set by YouTube Music),
// otherwise the video title without the artist part and "(Official Video)"-like noise.
func (in *Info) SongTitle() string {
	if t := strings.TrimSpace(in.Track); t != "" {
		return t
	}
	t, _ := splitTitle(in.Title, in.channel())
	return t
}

// ArtistName returns the artist from the metadata or the video title ("" if unknown).
func (in *Info) ArtistName() string {
	for _, s := range []string{in.Artist, in.Creator} {
		if s = strings.TrimSpace(s); s != "" {
			// "A, B, C" -> "A"
			if i := strings.Index(s, ","); i > 0 {
				s = strings.TrimSpace(s[:i])
			}
			return s
		}
	}
	if in.Track == "" {
		_, a := splitTitle(in.Title, in.channel())
		return a
	}
	return ""
}

// UploaderName returns who posted the video: the YouTube channel, the niconico user or channel, the
// X account's display name. A YouTube Music "Artist - Topic" channel gives just "Artist".
func (in *Info) UploaderName() string {
	return strings.TrimSpace(topicSuffix.ReplaceAllString(in.channel(), ""))
}

var topicSuffix = regexp.MustCompile(`(?i)\s*-\s*topic$`)

func (in *Info) channel() string {
	if in.Channel != "" {
		return in.Channel
	}
	return in.Uploader
}

// ReadInfo reads a yt-dlp .info.json file.
func ReadInfo(path string) (*Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var in Info
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, err
	}
	return &in, nil
}

// Download is a finished download.
type Download struct {
	Audio     string // audio file (m4a when available)
	InfoJSON  string // "" if missing
	Thumbnail string // jpg next to the audio, "" if missing
	Info      *Info  // nil if the info file could not be read
}

// Progress is reported while downloading. Fraction is 0..1, or -1 when unknown.
type Progress struct {
	Fraction float64
	Line     string
}

var progressLine = regexp.MustCompile(`^\[wmu\]\s*(\S+)/(\S+)`)

// Fetch downloads the audio of url into dir as <id>.<ext> together with <id>.info.json and <id>.jpg.
// AAC (m4a) is preferred because the Walkman plays it without re-encoding. A URL can give several
// files (an X post with several videos); they are returned in order.
func (y *YtDlp) Fetch(ctx context.Context, url, dir string, progress func(Progress)) ([]*Download, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	args := []string{
		"-f", "bestaudio[ext=m4a]/bestaudio/best",
		// keep only the audio, without re-encoding (m4a for AAC); needed for X, where posts have no audio-only stream
		"-x", "--audio-format", "best",
		"--no-playlist", "--no-warnings",
		"-o", filepath.Join(dir, "%(id)s.%(ext)s"),
		"-o", "thumbnail:" + filepath.Join(dir, "%(id)s.%(ext)s"),
		"--write-info-json", "--write-thumbnail", "--convert-thumbnails", "jpg",
		"--newline", "--progress",
		"--progress-template", "download:[wmu] %(progress.downloaded_bytes)s/%(progress.total_bytes,progress.total_bytes_estimate)s",
		"--no-simulate", "--print", "after_move:[wmu-file] %(filepath)s",
		"--", url,
	}
	cmd := y.command(ctx, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var files []string
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if p, ok := strings.CutPrefix(line, "[wmu-file] "); ok {
			files = append(files, strings.TrimSpace(p))
			continue
		}
		if progress == nil {
			continue
		}
		if m := progressLine.FindStringSubmatch(line); m != nil {
			done, _ := strconv.ParseFloat(m[1], 64)
			total, _ := strconv.ParseFloat(m[2], 64)
			f := -1.0
			if total > 0 {
				f = min(done/total, 1)
			}
			progress(Progress{Fraction: f, Line: line})
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("yt-dlp: %s", cookieHint(lastLine(stderr.String(), err)))
	}
	if len(files) == 0 {
		return nil, errors.New("yt-dlp: ダウンロードしたファイルの場所が分かりませんでした")
	}
	var out []*Download
	for _, file := range files {
		d := &Download{Audio: file}
		base := strings.TrimSuffix(file, filepath.Ext(file))
		if _, err := os.Stat(base + ".info.json"); err == nil {
			d.InfoJSON = base + ".info.json"
			d.Info, _ = ReadInfo(d.InfoJSON)
		}
		if d.Info != nil {
			if u := d.Info.cleanThumbnail(); u != "" {
				replaceThumbnail(ctx, u, base+".jpg")
			}
		}
		if _, err := os.Stat(base + ".jpg"); err == nil {
			d.Thumbnail = base + ".jpg"
			squareThumbnail(d.Thumbnail)
		}
		out = append(out, d)
	}
	return out, nil
}

func (y *YtDlp) command(ctx context.Context, args ...string) *exec.Cmd {
	if y.Login {
		args = append([]string{"--cookies-from-browser", "firefox"}, args...)
	}
	cmd := exec.CommandContext(ctx, y.Path, args...)
	hideWindow(cmd)
	// yt-dlp prints UTF-8 regardless of the console code page
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	return cmd
}

func (y *YtDlp) run(ctx context.Context, args ...string) ([]byte, error) {
	var stderr strings.Builder
	cmd := y.command(ctx, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("yt-dlp: %s", cookieHint(lastLine(stderr.String(), err)))
	}
	return out, nil
}

func lastLine(s string, err error) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return err.Error()
}

// squareThumbnail makes a video thumbnail square in place (bars trimmed, centre-cropped) so it
// works as a cover. The original is kept as <name>.orig.jpg so the crop can be changed in the
// app (OriginalThumbnail). Square ones are left alone, so running it again on an existing download
// changes nothing. Errors keep the original.
func squareThumbnail(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	out, changed, err := artwork.SquareFit(b, 720, 92)
	if err != nil || !changed {
		return
	}
	os.WriteFile(origPath(path), b, 0o644)
	writeReplacing(path, out)
}

// writeReplacing replaces path with data through a temporary file. On Windows the rename fails
// while another program (yt-dlp finishing, a virus scanner) still has the file open, so it is
// retried for a few seconds; the temporary file never stays behind.
func writeReplacing(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	var err error
	for i := 0; i < 30; i++ {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	os.Remove(tmp)
	return err
}

// replaceThumbnail downloads url (any JPEG/PNG/WebP) and saves it as the JPEG thumbnail jpg.
// Errors keep the thumbnail yt-dlp saved.
func replaceThumbnail(ctx context.Context, url, jpg string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil {
		return
	}
	if out, err := artwork.ToJPEG(b, 92); err == nil {
		writeReplacing(jpg, out)
	}
}

func origPath(jpg string) string { return strings.TrimSuffix(jpg, filepath.Ext(jpg)) + ".orig.jpg" }

// OriginalThumbnail returns the video thumbnail as downloaded (before it was made square) for the
// audio file audio, or nil: <name>.orig.jpg next to it, or cover.orig.jpg in a chapter folder.
func OriginalThumbnail(audio string) []byte {
	for _, p := range []string{
		strings.TrimSuffix(audio, filepath.Ext(audio)) + ".orig.jpg",
		filepath.Join(filepath.Dir(audio), "cover.orig.jpg"),
	} {
		if b, err := os.ReadFile(p); err == nil {
			return b
		}
	}
	return nil
}

// DefaultDir is where downloads are kept: %USERPROFILE%\Music\WM-Uploader.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Music", "WM-Uploader"), nil
}
