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
	// origs holds the uncropped picture a cover was made from (a video thumbnail before it was
	// made square, or the picture before CropCover), so the crop can be changed again.
	origs map[string][]byte
	// sess is the opened player with the edits not yet written (see session.go).
	sess   *session
	busy   atomic.Bool
	nextID atomic.Int64
	dl     downloader
	// prof is the profile of the player shown last (format plan, artist limit); generation 7 until one is opened.
	prof core.Profile
}

func NewApp() *App {
	p, _ := core.ProfileFor(7)
	return &App{covers: map[string][]byte{}, origs: map[string][]byte{}, prof: p}
}

func (a *App) profile() core.Profile {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prof
}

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
	Identity  core.Identity       `json:"identity"`
	Profile   core.Profile        `json:"profile"`
	Tracks    []core.TrackInfo    `json:"tracks"`
	TotalMs   uint64              `json:"totalMs"`
	Playlists []core.PlaylistInfo `json:"playlists"`
	// GenError is set when the player cannot be used as identified (unknown or unsupported
	// generation); NeedsGen means the user can fix it by choosing the generation.
	GenError string `json:"genError"`
	NeedsGen bool   `json:"needsGen"`
	// Changes lists the edits made in the app that are not written to the player yet.
	Changes []string `json:"changes"`
}

// GenChoice is a generation the user can pick for an unidentified player.
type GenChoice struct {
	Gen      int    `json:"gen"`
	Examples string `json:"examples"`
	Features string `json:"features"`
}

// GenChoices lists the supported generations.
func (a *App) GenChoices() []GenChoice {
	var out []GenChoice
	for g := core.MinGen; g <= core.MaxGen; g++ {
		f := "MP3 のみ・ジャケットなし"
		if g == 7 {
			f = "MP3 / AAC・ジャケットあり"
		}
		out = append(out, GenChoice{Gen: g, Examples: core.GenExamples[g], Features: f})
	}
	return out
}

// SetGeneration remembers the generation of the player at drive (0 = back to automatic).
func (a *App) SetGeneration(drive string, gen int) error {
	if gen != 0 && (gen < core.MinGen || gen > core.MaxGen) {
		return fmt.Errorf("世代は %d〜%d で選んでください", core.MinGen, core.MaxGen)
	}
	d, err := device.Open(drive)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.sess = nil // read the player again with the new generation
	a.mu.Unlock()
	return d.SaveGeneration(gen)
}

// GetLibrary identifies the player and lists its tracks as edited in the app (edits not yet
// written included). A player that cannot be used yet (unknown generation) is returned with
// GenError set instead of failing.
func (a *App) GetLibrary(drive string) (*LibraryView, error) {
	d, err := device.Open(drive)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.openSession(drive, false)
	if err != nil {
		id := core.Identify(d)
		v := &LibraryView{Device: deviceInfo(d), Identity: id, Tracks: []core.TrackInfo{}, Playlists: []core.PlaylistInfo{}, Changes: []string{}}
		if _, err2 := core.ProfileFor(id.Gen); err2 != nil {
			v.GenError = err2.Error()
			v.NeedsGen = errors.Is(err2, core.ErrUnknownGeneration) || id.Source == "user"
			return v, nil
		}
		return nil, err
	}
	lib := s.lib
	v := &LibraryView{Device: deviceInfo(d), Identity: lib.Identity, Changes: append([]string{}, s.changes...)}
	a.prof = lib.Profile
	v.Profile = lib.Profile
	v.Tracks, v.Playlists = lib.Tracks(), lib.Playlists()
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

// TrackCover returns the cover of a track (as edited in the app) as a data URL ("" if none).
func (a *App) TrackCover(drive string, id int) (string, error) {
	b, err := a.trackCover(drive, id)
	if err != nil || b == nil {
		return "", err
	}
	return dataURL(b), nil
}

func (a *App) trackCover(drive string, id int) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.openSession(drive, false)
	if err != nil {
		return nil, err
	}
	return s.lib.TrackCover(id)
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
	pl := core.PlanFor(in, false, a.profile())
	it.Convert, it.Reason, it.Mode = pl.Convert, pl.Reason, pl.Mode
	var size int64
	if st, err := os.Stat(p); err == nil {
		size = st.Size()
	}
	it.EstBytes = core.EstimateBytes(in, pl, size, 0)
	if c := core.FindCover(a.ctx, p, in); c != nil {
		a.mu.Lock()
		a.covers[it.ID] = c
		if o := source.OriginalThumbnail(p); o != nil {
			a.origs[it.ID] = o
		}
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
	delete(a.origs, itemID)
	a.mu.Unlock()
	return pv, nil
}

// ClearCover removes a queue item's cover.
func (a *App) ClearCover(itemID string) {
	a.mu.Lock()
	delete(a.covers, itemID)
	delete(a.origs, itemID)
	a.mu.Unlock()
}

// CheckArtist validates an artist name against the current player's limit; returns "" when valid.
func (a *App) CheckArtist(name string) string {
	if _, err := core.NormalizeArtistMax(name, a.profile().ArtistMaxCols); err != nil {
		return err.Error()
	}
	return ""
}

// ArtistWidth returns the display width used for the 12-column limit.
func (a *App) ArtistWidth(name string) int { return core.DisplayWidth(strings.TrimSpace(name)) }

// ---- transfer (writes the queue and the collected edits) ----

type TransferItem struct {
	ID       string `json:"id"`
	CoverKey string `json:"coverKey"` // key of the cover to use ("" = none, "dev:<track ID>" = that track's cover)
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
	Status  string `json:"status"` // "done", "error", "commit", "backup", "apply"
	Message string `json:"message"`
	TrackID int    `json:"trackId"`
}

func (a *App) emit(p Progress) { runtime.EventsEmit(a.ctx, "transfer:progress", p) }

// Transfer writes everything to the player in one go, after one backup: first the edits collected
// in the app (tags, moves, covers, playlists, removals), then the queued items. Progress is
// reported with "transfer:progress" events.
func (a *App) Transfer(drive string, items []TransferItem) (string, error) {
	if !a.busy.CompareAndSwap(false, true) {
		return "", errors.New("別の処理を実行中です")
	}
	defer a.busy.Store(false)
	a.mu.Lock()
	s, err := a.openSession(drive, false)
	a.mu.Unlock()
	if err != nil {
		return "", err
	}
	lib := s.lib
	changes := len(s.changes)
	if len(items) == 0 && changes == 0 {
		return "", errors.New("書き込む変更がありません")
	}
	for _, it := range items {
		if _, err := lib.NormalizeArtist(it.Artist); err != nil {
			return "", fmt.Errorf("%s: %w", it.Title, err)
		}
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
	if _, err := device.Backup(lib.Dev, root); err != nil {
		return "", err
	}
	// from here on the session is spent: the player is read again afterwards
	defer func() {
		a.mu.Lock()
		if a.sess == s {
			a.sess = nil
		}
		a.mu.Unlock()
	}()
	if changes > 0 {
		a.emit(Progress{Status: "apply", Total: len(items), Message: fmt.Sprintf("変更を書き込み中（%d 件）…", changes)})
	}
	removed, err := lib.ApplyStaged()
	if err != nil {
		return "", fmt.Errorf("変更の書き込みに失敗しました（書き込む前の状態はバックアップから戻せます）: %w", err)
	}
	devCovers := map[string][]byte{}
	var add []core.AddItem
	for _, it := range items {
		t, al, g := it.Title, it.Album, it.Genre
		var cover []byte
		if id, ok := strings.CutPrefix(it.CoverKey, "dev:"); ok {
			if c, seen := devCovers[id]; seen {
				cover = c
			} else if n, err := strconv.Atoi(id); err == nil {
				cover, _ = lib.TrackCover(n)
				devCovers[id] = cover
			}
		} else {
			a.mu.Lock()
			cover = a.covers[it.CoverKey]
			a.mu.Unlock()
		}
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
	if len(items) > 0 && ok == 0 && changes == 0 {
		return "", errors.New("転送できた曲がありません")
	}
	a.emit(Progress{Status: "commit", Total: len(items), Message: "データベースを書き込み中…"})
	if err := lib.Commit(); err != nil {
		lib.RollbackOMA(results)
		return "", fmt.Errorf("データベースの書き込みに失敗しました（追加した曲は取り消しました。書き込む前の状態はバックアップから戻せます）: %w", err)
	}
	var msg []string
	if len(items) > 0 {
		msg = append(msg, fmt.Sprintf("%d/%d 曲を転送しました", ok, len(items)))
	}
	if changes > 0 {
		msg = append(msg, fmt.Sprintf("%d 件の変更を書き込みました", changes))
	}
	if err := lib.DeleteOMA(removed); err != nil {
		msg = append(msg, "削除した曲のファイルの一部を消せませんでした: "+err.Error())
	}
	return strings.Join(msg, "。"), nil
}

// ---- edits of the tracks on the player (kept in the app until Transfer) ----

// RemoveTracks removes tracks from the player.
func (a *App) RemoveTracks(drive string, ids []int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		what := countLabel(l, ids) + "を削除"
		return what, l.Remove(ids)
	})
}

// ArtistMaxCols is exposed so the UI can show the limit.
// 0 means no width limit (only the DB's 61 characters).
func (a *App) ArtistMaxCols() int { return a.profile().ArtistMaxCols }

// artistFits tells whether a suggested artist name fits the current player.
func (a *App) artistFits(name string) bool {
	_, err := core.NormalizeArtistMax(name, a.profile().ArtistMaxCols)
	return err == nil
}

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

// CoverImage is a picture shown in the crop editor (scaled down); Width/Height are the original size.
type CoverImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (a *App) coverSource(key string) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b := a.origs[key]; b != nil {
		return b
	}
	return a.covers[key]
}

// CoverSource returns the picture the cover key can be cropped from: the uncropped original
// (e.g. the whole video thumbnail) when known, otherwise the cover itself.
func (a *App) CoverSource(key string) (*CoverImage, error) {
	src := a.coverSource(key)
	if src == nil {
		return nil, errors.New("画像がありません")
	}
	b, w, h, err := artwork.Fit(src, 1200, 90)
	if err != nil {
		return nil, err
	}
	return &CoverImage{URL: dataURL(b), Width: w, Height: h}, nil
}

// CropCover cuts the square (x, y, side) (pixels of the original picture) out of the source of
// srcKey and makes it the cover dstKey. The original is kept so the crop can be changed again.
// Returns the preview.
func (a *App) CropCover(srcKey, dstKey string, x, y, side int) (string, error) {
	src := a.coverSource(srcKey)
	if src == nil {
		return "", errors.New("画像がありません")
	}
	out, err := artwork.Crop(src, x, y, side, 600, 92)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.covers[dstKey] = out
	a.origs[dstKey] = src
	a.mu.Unlock()
	return preview(out), nil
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
	CoverKey   string           `json:"coverKey"` // key of a new cover picture (see SetCoverFromFile; "" = keep)
	ClearCover bool             `json:"clearCover"`
}

// EditAlbum renames an album, changes its artist, track order, titles and cover.
func (a *App) EditAlbum(drive string, req AlbumEditRequest) error {
	if msg := a.CheckArtist(req.Artist); msg != "" {
		return errors.New(msg)
	}
	e := core.AlbumEdit{Album: strings.TrimSpace(req.Album), Artist: req.Artist, ClearCover: req.ClearCover}
	for _, t := range req.Tracks {
		e.Tracks = append(e.Tracks, core.AlbumTrack{ID: t.ID, Title: t.Title})
	}
	if req.CoverKey != "" {
		a.mu.Lock()
		e.Cover = a.covers[req.CoverKey]
		a.mu.Unlock()
		if e.Cover == nil {
			return errors.New("ジャケットの画像が見つかりません。選び直してください")
		}
	}
	return a.stage(drive, func(l *core.Library) (string, error) {
		if len(e.Tracks) == 0 {
			return "", errors.New("曲がありません")
		}
		what := albumLabel(l, e.Tracks[0].ID) + "を編集"
		return what, l.EditAlbum(e)
	})
}

// MoveTracks moves tracks into the album of track target.
func (a *App) MoveTracks(drive string, ids []int, target int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		what := countLabel(l, ids) + "を" + albumLabel(l, target) + "へ移動"
		return what, l.MoveTracks(ids, target)
	})
}

// SetAlbumCover sets a picture file as the cover of the album of track id.
func (a *App) SetAlbumCover(drive string, id int, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return a.stage(drive, func(l *core.Library) (string, error) {
		return albumLabel(l, id) + "のジャケットを変更", l.SetAlbumCover(id, b)
	})
}

// ---- playlists (index = position in the list, 0-based) ----

func plLabel(l *core.Library, i int) string {
	if i >= 0 && i < len(l.DB.Playlists) {
		return "プレイリスト「" + l.DB.Playlists[i].Name + "」"
	}
	return "プレイリスト"
}

// CreatePlaylist makes a playlist with the given tracks (may be empty).
func (a *App) CreatePlaylist(drive, name string, ids []int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		_, err := l.CreatePlaylist(name, ids)
		return "プレイリスト「" + strings.TrimSpace(name) + "」を作成", err
	})
}

// RenamePlaylist renames playlist i.
func (a *App) RenamePlaylist(drive string, i int, name string) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		what := plLabel(l, i) + "の名前を変更"
		return what, l.RenamePlaylist(i, name)
	})
}

// DeletePlaylist deletes playlist i (the tracks stay).
func (a *App) DeletePlaylist(drive string, i int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		what := plLabel(l, i) + "を削除"
		return what, l.DeletePlaylist(i)
	})
}

// AddToPlaylist appends tracks to playlist i.
func (a *App) AddToPlaylist(drive string, i int, ids []int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		return plLabel(l, i) + "に" + countLabel(l, ids) + "を追加", l.AddToPlaylist(i, ids)
	})
}

// SetPlaylistTracks replaces the tracks of playlist i (used for reordering and removing).
func (a *App) SetPlaylistTracks(drive string, i int, ids []int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		return plLabel(l, i) + "の曲を変更", l.SetPlaylistTracks(i, ids)
	})
}

// MovePlaylist moves playlist i to position to.
func (a *App) MovePlaylist(drive string, i, to int) error {
	return a.stage(drive, func(l *core.Library) (string, error) {
		return plLabel(l, i) + "を並べ替え", l.MovePlaylist(i, to)
	})
}
