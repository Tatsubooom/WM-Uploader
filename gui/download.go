package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/source"
)

// downloader runs yt-dlp downloads one at a time, independently of device operations.
type downloader struct {
	mu      sync.Mutex
	run     sync.Mutex // held while a download runs
	ctx     context.Context
	cancel  context.CancelFunc
	pending int
	login   bool // use Firefox's login (source.YtDlp.Login)
}

type YtDlpStatus struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Path      string `json:"path"`
	Error     string `json:"error"`
}

// YtDlpStatus reports whether yt-dlp is installed and its version.
func (a *App) YtDlpStatus() YtDlpStatus {
	var st YtDlpStatus
	y, err := source.Find()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.Installed, st.Path = true, y.Path
	if v, err := y.Version(a.ctx); err == nil {
		st.Version = v
	} else {
		st.Error = err.Error()
	}
	return st
}

// ytdlp finds yt-dlp and applies the login setting.
func (a *App) ytdlp() (*source.YtDlp, error) {
	y, err := source.Find()
	if err != nil {
		return nil, err
	}
	a.dl.mu.Lock()
	y.Login = a.dl.login
	a.dl.mu.Unlock()
	return y, nil
}

// SetLogin turns on or off the use of Firefox's login (the user's own lists, X posts that need a
// login). Logging out also forgets the niconico login kept in memory.
func (a *App) SetLogin(on bool) {
	a.dl.mu.Lock()
	a.dl.login = on
	a.dl.mu.Unlock()
	if !on {
		source.ForgetLogin()
	}
}

// MyLists returns the user's lists on site ("youtube" / "niconico"): liked videos, watch later and
// every playlist / mylist, each opened with Library. Used to check the login, too.
func (a *App) MyLists(site string) ([]source.Item, error) {
	y, err := a.ytdlp()
	if err != nil {
		return nil, err
	}
	return y.MyLists(a.ctx, site)
}

// Search searches site ("youtube" / "niconico") with words, or lists the entries of a URL
// (a video, playlist or X post).
func (a *App) Search(site, query string, count int) ([]source.Item, error) {
	y, err := a.ytdlp()
	if err != nil {
		return nil, err
	}
	return y.Search(a.ctx, site, query, count)
}

// Library reads a page (1-based) of one of the user's own lists (liked videos, watch later,
// playlists / mylists; see source.Library) with Firefox's login.
func (a *App) Library(list string, page int) (*source.LibraryPage, error) {
	y, err := a.ytdlp()
	if err != nil {
		return nil, err
	}
	return y.Library(a.ctx, list, page)
}

type DownloadRequest struct {
	Key   string `json:"key"` // set by the frontend; echoed in events
	URL   string `json:"url"`
	Album string `json:"album"` // album name for the queue ("" = from the video metadata, else the title)
	Split bool   `json:"split"` // cut videos with chapters into one track per chapter
}

type DownloadEvent struct {
	Key      string      `json:"key"`
	Status   string      `json:"status"` // "waiting", "downloading", "done", "error", "cancelled"
	Fraction float64     `json:"fraction"`
	Message  string      `json:"message"`
	Items    []QueueItem `json:"items,omitempty"` // set when done (several for an X post with several videos)
}

func (a *App) emitDL(e DownloadEvent) { runtime.EventsEmit(a.ctx, "download:progress", e) }

// Download queues downloads; they run one by one in the background. Each finished download is
// analysed like a dropped file and sent with a "download:progress" event (status "done").
func (a *App) Download(reqs []DownloadRequest) error {
	y, err := a.ytdlp()
	if err != nil {
		return err
	}
	d := &a.dl
	d.mu.Lock()
	if d.ctx == nil || d.ctx.Err() != nil {
		d.ctx, d.cancel = context.WithCancel(a.ctx)
	}
	ctx := d.ctx
	d.pending += len(reqs)
	d.mu.Unlock()
	for _, r := range reqs {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "waiting"})
	}
	go func() {
		for _, r := range reqs {
			a.downloadOne(ctx, y, r)
			d.mu.Lock()
			d.pending--
			d.mu.Unlock()
		}
	}()
	return nil
}

// downloadOne downloads into a temporary folder of its own (tempfiles.go): it is deleted when the
// download is cancelled or fails, and otherwise when its songs leave the queue.
func (a *App) downloadOne(ctx context.Context, y *source.YtDlp, r DownloadRequest) {
	d := &a.dl
	d.run.Lock()
	defer d.run.Unlock()
	if ctx.Err() != nil {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "cancelled", Message: "取り消しました"})
		return
	}
	dir, err := a.temp.newDir()
	if err != nil {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "error", Message: err.Error()})
		return
	}
	var ids []string
	defer func() { a.temp.own(dir, r.Key, ids) }() // no items: the folder is deleted
	a.emitDL(DownloadEvent{Key: r.Key, Status: "downloading", Fraction: -1})
	res, err := y.Fetch(ctx, r.URL, dir, func(p source.Progress) {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "downloading", Fraction: p.Fraction})
	})
	if err == nil && ctx.Err() != nil {
		err = ctx.Err() // cancelled while the files were being finished
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			a.emitDL(DownloadEvent{Key: r.Key, Status: "cancelled", Message: "取り消しました"})
		} else {
			a.emitDL(DownloadEvent{Key: r.Key, Status: "error", Message: err.Error()})
		}
		return
	}
	var items []QueueItem
	var errs []string
	for i, d := range res {
		if r.Split {
			parts, err := source.SplitChapters(ctx, d)
			if err != nil {
				errs = append(errs, err.Error())
			} else if len(parts) > 0 {
				items = append(items, a.chapterItems(d, parts, r.Album)...)
				continue
			}
		}
		it := a.probeOne(d.Audio, false)
		if it.Error != "" {
			errs = append(errs, it.Error)
			continue
		}
		if d.Info != nil {
			it.Title = d.Info.SongTitle()
			it.Album = strings.TrimSpace(d.Info.Album)
			if d.Info.TrackNumber > 0 {
				it.TrackNo = d.Info.TrackNumber
			}
			// the uploader (channel / user / account) as the artist; the user can edit it in the queue
			if ar := d.Info.UploaderName(); ar != "" {
				it.Artist, it.ArtistWidth = ar, core.DisplayWidth(ar)
			}
		}
		if al := strings.TrimSpace(r.Album); al != "" {
			it.Album, it.Group = al, al
		} else if len(res) > 1 && it.Album == "" && len(items) > 0 {
			it.Album = items[0].Album // several videos of one post stay in one album
		} else if len(res) > 1 && it.Album == "" {
			it.Album = it.Title
		}
		if len(res) > 1 && it.Group == "" {
			it.Group = it.Album // several videos of one post: one playlist
		}
		if len(res) > 1 && it.TrackNo == 0 {
			it.TrackNo = i + 1
		}
		items = append(items, it)
	}
	if ctx.Err() != nil {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "cancelled", Message: "取り消しました"})
		return
	}
	if len(items) == 0 {
		a.emitDL(DownloadEvent{Key: r.Key, Status: "error", Message: strings.Join(errs, "; ")})
		return
	}
	for i := range items {
		ids = append(ids, items[i].ID)
		// every download has a folder of its own; the queue puts songs with the same playlist
		// name into one group only when their Dir is the same
		items[i].Dir = "download"
	}
	a.emitDL(DownloadEvent{Key: r.Key, Status: "done", Fraction: 1, Items: items})
}

// chapterItems turns the chapters of one video into the tracks of one album
// (named after the video unless album is given).
func (a *App) chapterItems(d *source.Download, parts []source.Part, album string) []QueueItem {
	album = strings.TrimSpace(album)
	if album == "" {
		album = strings.TrimSpace(d.Info.Album)
	}
	if album == "" {
		album = d.Info.SongTitle()
	}
	var items []QueueItem
	for _, p := range parts {
		it := a.probeOne(p.Path, true)
		if it.Error != "" {
			continue
		}
		it.Title, it.Album, it.TrackNo, it.Group = p.Title, album, p.No, album
		if ar := d.Info.UploaderName(); ar != "" {
			it.Artist, it.ArtistWidth = ar, core.DisplayWidth(ar)
		}
		items = append(items, it)
	}
	return items
}

// CancelDownloads stops the running download and drops the waiting ones.
func (a *App) CancelDownloads() {
	a.dl.mu.Lock()
	if a.dl.cancel != nil {
		a.dl.cancel()
	}
	a.dl.mu.Unlock()
}

// releaseDownloads frees the files of queue items that are transferred or removed from the queue.
// A download whose songs are all gone is reported with a "download:released" event (its key), so
// that the search result can be downloaded again.
func (a *App) releaseDownloads(itemIDs ...string) {
	for _, k := range a.temp.release(itemIDs...) {
		runtime.EventsEmit(a.ctx, "download:released", k)
	}
}

// wait waits up to timeout for the running download to stop.
func (d *downloader) wait(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		d.run.Lock()
		d.run.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}
