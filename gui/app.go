package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Tatsubooom/WM-Uploader/internal/archive"
	"github.com/Tatsubooom/WM-Uploader/internal/artwork"
	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
	"github.com/Tatsubooom/WM-Uploader/internal/source"
)

// App is bound to the frontend; its exported methods are callable from JavaScript.
type App struct {
	ctx context.Context

	mu     sync.Mutex
	covers map[string][]byte // queue item ID -> cover picture (original bytes)
	busy   atomic.Bool
	nextID atomic.Int64
	dl     downloader
}

func NewApp() *App { return &App{covers: map[string][]byte{}} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// ---- devices / library ----

type DeviceInfo struct {
	Drive      string `json:"drive"`
	Label      string `json:"label"`
	Serial     string `json:"serial"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

func deviceInfo(d *device.Device) DeviceInfo {
	free, total := d.Space()
	return DeviceInfo{Drive: strings.TrimRight(d.Root, `\`), Label: d.Label, Serial: d.ID(), FreeBytes: free, TotalBytes: total}
}

// ListDevices returns the connected Walkmans (drives with an OMGAUDIO folder).
func (a *App) ListDevices() ([]DeviceInfo, error) {
	ds, err := device.Find()
	if err != nil {
		return nil, err
	}
	out := []DeviceInfo{}
	for _, d := range ds {
		out = append(out, deviceInfo(d))
	}
	return out, nil
}

type LibraryView struct {
	Device    DeviceInfo          `json:"device"`
	Tracks    []core.TrackInfo    `json:"tracks"`
	TotalMs   uint64              `json:"totalMs"`
	Playlists []core.PlaylistInfo `json:"playlists"`
}

// GetLibrary lists the tracks on the device.
func (a *App) GetLibrary(drive string) (*LibraryView, error) {
	d, err := device.Open(drive)
	if err != nil {
		return nil, err
	}
	lib, err := core.Open(d)
	if err != nil {
		return nil, err
	}
	v := &LibraryView{Device: deviceInfo(d), Tracks: lib.Tracks(), Playlists: lib.Playlists()}
	if v.Tracks == nil {
		v.Tracks = []core.TrackInfo{}
	}
	sort.SliceStable(v.Tracks, func(i, j int) bool {
		x, y := v.Tracks[i], v.Tracks[j]
		if x.Artist != y.Artist {
			return strings.ToLower(x.Artist) < strings.ToLower(y.Artist)
		}
		if x.Album != y.Album {
			return strings.ToLower(x.Album) < strings.ToLower(y.Album)
		}
		if x.TrackNo != y.TrackNo {
			return x.TrackNo < y.TrackNo
		}
		return x.ID < y.ID
	})
	for _, t := range v.Tracks {
		v.TotalMs += uint64(t.LengthMs)
	}
	return v, nil
}

func dataURL(jpg []byte) string {
	if len(jpg) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
}

// TrackCover returns the cover embedded in a track as a data URL ("" if none).
func (a *App) TrackCover(drive string, id int) (string, error) {
	d, err := device.Open(drive)
	if err != nil {
		return "", err
	}
	lib, err := core.Open(d)
	if err != nil {
		return "", err
	}
	b, err := lib.TrackCover(id)
	if err != nil || b == nil {
		return "", err
	}
	return dataURL(b), nil
}

// ---- queue ----

type QueueItem struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	FileName    string `json:"fileName"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	Genre       string `json:"genre"`
	DurationMs  int64  `json:"durationMs"`
	Codec       string `json:"codec"`
	SampleRate  int    `json:"sampleRate"`
	Convert     bool   `json:"convert"`
	Reason      string `json:"reason"`
	Mode        string `json:"mode"`
	Cover       string `json:"cover"` // preview data URL
	Error       string `json:"error"`
	Dir         string `json:"dir"`        // folder of the file
	Folder      string `json:"folder"`     // folder name (default album name for dropped folders)
	FromFolder  bool   `json:"fromFolder"` // the file came from a dropped folder
	TrackNo     int    `json:"trackNo"`    // track number from the tags
	ArtistWidth int    `json:"artistWidth"`
	EstBytes    int64  `json:"estBytes"` // estimated size on the device after conversion // display width of Artist (a suggestion, set for downloads)
}

var audioExts = map[string]bool{".mp3": true, ".m4a": true, ".mp4": true, ".aac": true, ".opus": true, ".ogg": true,
	".webm": true, ".flac": true, ".wav": true, ".aif": true, ".aiff": true, ".wma": true, ".alac": true}

// expand turns dropped paths into audio files. Folders and zips (purchased albums) become
// "folder" items that make one album; zips are extracted under Music\WM-Uploader\imports.
func expand(paths []string) (out []string, fromFolder map[string]bool, errs []QueueItem) {
	fromFolder = map[string]bool{}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !st.IsDir() && strings.EqualFold(filepath.Ext(p), ".zip") {
			files, err := extractZip(p)
			if err != nil {
				errs = append(errs, QueueItem{ID: "err", FileName: filepath.Base(p), Error: err.Error()})
				continue
			}
			for _, f := range files {
				fromFolder[f] = true
			}
			out = append(out, files...)
			continue
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		var files []string
		filepath.WalkDir(p, func(q string, de fs.DirEntry, err error) error {
			if err == nil && !de.IsDir() && audioExts[strings.ToLower(filepath.Ext(q))] {
				files = append(files, q)
			}
			return nil
		})
		sort.Strings(files)
		for _, f := range files {
			fromFolder[f] = true
		}
		out = append(out, files...)
	}
	return out, fromFolder, errs
}

func extractZip(p string) ([]string, error) {
	root, err := source.DefaultDir()
	if err != nil {
		return nil, err
	}
	_, files, err := archive.Extract(p, filepath.Join(root, "imports"))
	return files, err
}

func preview(b []byte) string {
	if b == nil {
		return ""
	}
	p, err := artwork.Prepare(b, 96, 85)
	if err != nil {
		return ""
	}
	return dataURL(p)
}

// ProbeFiles analyses dropped files and folders and returns queue items.
func (a *App) ProbeFiles(paths []string) []QueueItem {
	if err := media.Available(); err != nil {
		return []QueueItem{{ID: "err", Error: err.Error()}}
	}
	files, fromFolder, out := expand(paths)
	if out == nil {
		out = []QueueItem{}
	}
	for _, p := range files {
		out = append(out, a.probeOne(p, fromFolder[p]))
	}
	return out
}

// probeOne analyses one audio file and returns its queue item (Error is set on failure).
func (a *App) probeOne(p string, fromFolder bool) QueueItem {
	it := QueueItem{ID: strconv.FormatInt(a.nextID.Add(1), 10), Path: p, FileName: filepath.Base(p),
		Dir: filepath.Dir(p), Folder: filepath.Base(filepath.Dir(p)), FromFolder: fromFolder}
	in, err := media.Probe(a.ctx, p)
	if err != nil {
		it.Error = err.Error()
		return it
	}
	it.Title = in.Tag("title")
	if it.Title == "" {
		it.Title = strings.TrimSuffix(it.FileName, filepath.Ext(it.FileName))
	}
	it.Album, it.Genre = in.Tag("album"), in.Tag("genre")
	it.DurationMs = int64(in.Duration * 1000)
	it.TrackNo = in.TrackNo()
	it.Codec, it.SampleRate = in.Codec, in.SampleRate
	pl := core.Plan(in, false)
	it.Convert, it.Reason, it.Mode = pl.Convert, pl.Reason, pl.Mode
	var size int64
	if st, err := os.Stat(p); err == nil {
		size = st.Size()
	}
	it.EstBytes = core.EstimateBytes(in, pl, size, 0)
	if c := core.FindCover(a.ctx, p, in); c != nil {
		a.mu.Lock()
		a.covers[it.ID] = c
		a.mu.Unlock()
		it.Cover = preview(c)
	}
	return it
}

// ChooseCover lets the user pick a picture for a queue item; returns the new preview ("" if cancelled).
func (a *App) ChooseCover(itemID string) (string, error) {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "ジャケット画像を選択",
		Filters: []runtime.FileFilter{{DisplayName: "画像 (*.jpg;*.png;*.webp)", Pattern: "*.jpg;*.jpeg;*.png;*.webp"}},
	})
	if err != nil || p == "" {
		return "", err
	}
	return a.SetCoverFromFile(itemID, p)
}

// SetCoverFromFile sets a queue item's cover from a picture file (e.g. dropped on the item).
func (a *App) SetCoverFromFile(itemID, path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	pv := preview(b)
	if pv == "" {
		return "", errors.New("画像として読み込めませんでした")
	}
	a.mu.Lock()
	a.covers[itemID] = b
	a.mu.Unlock()
	return pv, nil
}

// ClearCover removes a queue item's cover.
func (a *App) ClearCover(itemID string) {
	a.mu.Lock()
	delete(a.covers, itemID)
	a.mu.Unlock()
}

// CheckArtist validates an artist name (6 full-width / 12 half-width); returns "" when valid.
func (a *App) CheckArtist(name string) string {
	if _, err := core.NormalizeArtist(name); err != nil {
		return err.Error()
	}
	return ""
}

// ArtistWidth returns the display width used for the 12-column limit.
func (a *App) ArtistWidth(name string) int { return core.DisplayWidth(strings.TrimSpace(name)) }

// ---- transfer / delete ----

type TransferItem struct {
	ID       string `json:"id"`
	CoverKey string `json:"coverKey"` // key of the cover to use ("" = none)
	TrackNo  int    `json:"trackNo"`
	Path     string `json:"path"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	Genre    string `json:"genre"`
}

type Progress struct {
	ItemID  string `json:"itemId"`
	Index   int    `json:"index"`
	Total   int    `json:"total"`
	Status  string `json:"status"` // "done", "error", "commit", "backup"
	Message string `json:"message"`
	TrackID int    `json:"trackId"`
}

func (a *App) emit(p Progress) { runtime.EventsEmit(a.ctx, "transfer:progress", p) }

// Transfer sends the items to the device. Progress is reported with "transfer:progress" events.
func (a *App) Transfer(drive string, items []TransferItem) (string, error) {
	if !a.busy.CompareAndSwap(false, true) {
		return "", errors.New("別の処理を実行中です")
	}
	defer a.busy.Store(false)
	d, err := device.Open(drive)
	if err != nil {
		return "", err
	}
	for _, it := range items {
		if msg := a.CheckArtist(it.Artist); msg != "" {
			return "", fmt.Errorf("%s: %s", it.Title, msg)
		}
	}
	lib, err := core.Open(d)
	if err != nil {
		return "", err
	}
	var check []core.AddItem
	for _, it := range items {
		t, al, g := it.Title, it.Album, it.Genre
		check = append(check, core.AddItem{Artist: it.Artist, Title: &t, Album: &al, Genre: &g})
	}
	if err := lib.CheckFits(check); err != nil {
		return "", err
	}
	a.emit(Progress{Status: "backup", Total: len(items), Message: "バックアップ中…"})
	root, err := device.BackupRoot()
	if err != nil {
		return "", err
	}
	if _, err := device.Backup(d, root); err != nil {
		return "", err
	}
	var add []core.AddItem
	for _, it := range items {
		t, al, g := it.Title, it.Album, it.Genre
		a.mu.Lock()
		cover := a.covers[it.CoverKey]
		a.mu.Unlock()
		no := it.TrackNo
		add = append(add, core.AddItem{Src: it.Path, Artist: it.Artist, Title: &t, Album: &al, Genre: &g, Cover: cover, TrackNo: &no})
	}
	results := lib.AddItems(a.ctx, add, core.AddOptions{}, func(i int, r core.AddResult) {
		p := Progress{ItemID: items[i].ID, Index: i, Total: len(items), Status: "done", TrackID: r.ID, Message: r.Reason}
		if r.Err != nil {
			p.Status, p.Message = "error", r.Err.Error()
		}
		a.emit(p)
	})
	ok := 0
	for _, r := range results {
		if r.Err == nil {
			ok++
		}
	}
	if ok == 0 {
		return "", errors.New("転送できた曲がありません")
	}
	a.emit(Progress{Status: "commit", Total: len(items), Message: "データベースを書き込み中…"})
	if err := lib.Commit(); err != nil {
		lib.RollbackOMA(results)
		return "", fmt.Errorf("データベースの書き込みに失敗しました（追加した曲は取り消しました）: %w", err)
	}
	return fmt.Sprintf("%d/%d 曲を転送しました", ok, len(items)), nil
}

// RemoveTracks deletes tracks from the device.
func (a *App) RemoveTracks(drive string, ids []int) error {
	if !a.busy.CompareAndSwap(false, true) {
		return errors.New("別の処理を実行中です")
	}
	defer a.busy.Store(false)
	d, err := device.Open(drive)
	if err != nil {
		return err
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	root, err := device.BackupRoot()
	if err != nil {
		return err
	}
	if _, err := device.Backup(d, root); err != nil {
		return err
	}
	return lib.Remove(ids)
}

// ArtistMaxCols is exposed so the UI can show the limit.
func (a *App) ArtistMaxCols() int { return core.ArtistMaxCols }

var _ = omg.MaxTrackID

// ---- images ----

// PickImage opens a file dialog for a picture and returns its path ("" if cancelled).
func (a *App) PickImage() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "ジャケット画像を選択",
		Filters: []runtime.FileFilter{{DisplayName: "画像 (*.jpg;*.png;*.webp)", Pattern: "*.jpg;*.jpeg;*.png;*.webp"}},
	})
}

// PreviewImage returns a small preview of a picture file as a data URL.
func (a *App) PreviewImage(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if pv := preview(b); pv != "" {
		return pv, nil
	}
	return "", errors.New("画像として読み込めませんでした")
}

// ---- album edit on the device ----

type AlbumTrackEdit struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type AlbumEditRequest struct {
	Tracks     []AlbumTrackEdit `json:"tracks"` // in the new order
	Album      string           `json:"album"`
	Artist     string           `json:"artist"`
	CoverPath  string           `json:"coverPath"` // new cover picture ("" = keep)
	ClearCover bool             `json:"clearCover"`
}

// EditAlbum renames an album, changes its artist, track order, titles and cover on the device.
func (a *App) EditAlbum(drive string, req AlbumEditRequest) error {
	if !a.busy.CompareAndSwap(false, true) {
		return errors.New("別の処理を実行中です")
	}
	defer a.busy.Store(false)
	if msg := a.CheckArtist(req.Artist); msg != "" {
		return errors.New(msg)
	}
	e := core.AlbumEdit{Album: strings.TrimSpace(req.Album), Artist: req.Artist, ClearCover: req.ClearCover}
	for _, t := range req.Tracks {
		e.Tracks = append(e.Tracks, core.AlbumTrack{ID: t.ID, Title: t.Title})
	}
	if req.CoverPath != "" {
		b, err := os.ReadFile(req.CoverPath)
		if err != nil {
			return err
		}
		e.Cover = b
	}
	d, err := device.Open(drive)
	if err != nil {
		return err
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	root, err := device.BackupRoot()
	if err != nil {
		return err
	}
	if _, err := device.Backup(d, root); err != nil {
		return err
	}
	if err := lib.EditAlbum(e); err != nil {
		return err
	}
	return lib.Commit()
}

func (a *App) withLibrary(drive string, f func(*core.Library) error) error {
	if !a.busy.CompareAndSwap(false, true) {
		return errors.New("別の処理を実行中です")
	}
	defer a.busy.Store(false)
	d, err := device.Open(drive)
	if err != nil {
		return err
	}
	lib, err := core.Open(d)
	if err != nil {
		return err
	}
	root, err := device.BackupRoot()
	if err != nil {
		return err
	}
	if _, err := device.Backup(d, root); err != nil {
		return err
	}
	if err := f(lib); err != nil {
		return err
	}
	return lib.Commit()
}

// MoveTracks moves tracks on the device into the album of track target.
func (a *App) MoveTracks(drive string, ids []int, target int) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.MoveTracks(ids, target) })
}

// SetAlbumCover sets a picture file as the cover of the album of track id on the device.
func (a *App) SetAlbumCover(drive string, id int, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return a.withLibrary(drive, func(l *core.Library) error { return l.SetAlbumCover(id, b) })
}

// ---- playlists (index = position in the list, 0-based) ----

// CreatePlaylist makes a playlist with the given tracks (may be empty).
func (a *App) CreatePlaylist(drive, name string, ids []int) error {
	return a.withLibrary(drive, func(l *core.Library) error { _, err := l.CreatePlaylist(name, ids); return err })
}

// RenamePlaylist renames playlist i.
func (a *App) RenamePlaylist(drive string, i int, name string) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.RenamePlaylist(i, name) })
}

// DeletePlaylist deletes playlist i (the tracks stay).
func (a *App) DeletePlaylist(drive string, i int) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.DeletePlaylist(i) })
}

// AddToPlaylist appends tracks to playlist i.
func (a *App) AddToPlaylist(drive string, i int, ids []int) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.AddToPlaylist(i, ids) })
}

// SetPlaylistTracks replaces the tracks of playlist i (used for reordering and removing).
func (a *App) SetPlaylistTracks(drive string, i int, ids []int) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.SetPlaylistTracks(i, ids) })
}

// MovePlaylist moves playlist i to position to.
func (a *App) MovePlaylist(drive string, i, to int) error {
	return a.withLibrary(drive, func(l *core.Library) error { return l.MovePlaylist(i, to) })
}
