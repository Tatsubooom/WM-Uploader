// Package core implements the use cases shared by the CLI and (later) the UI:
// listing, adding and removing tracks on a Walkman.
package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/media"
	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Library is an opened Walkman database.
type Library struct {
	Dev      *device.Device
	DB       *omg.DB
	Identity Identity
	Profile  Profile
	// stage holds edits not yet written to the device (see Stage); nil writes them at once.
	stage *staged
}

// Open identifies the player (see Identify), reads the DB and fills track numbers from the OMA
// headers. It fails with ErrUnknownGeneration when the player cannot be identified.
func Open(d *device.Device) (*Library, error) {
	return OpenAs(d, Identify(d))
}

// OpenGen opens the device as the given generation (tests, or a generation chosen by the user).
func OpenGen(d *device.Device, gen int) (*Library, error) {
	return OpenAs(d, Identity{Gen: gen, Source: "user"})
}

// OpenAs opens the device with an explicit identity.
func OpenAs(d *device.Device, id Identity) (*Library, error) {
	prof, err := ProfileFor(id.Gen)
	if err != nil {
		return nil, err
	}
	db, err := omg.Read(d.OMG())
	if err != nil {
		return nil, err
	}
	for _, t := range db.Tracks {
		if f, err := readOMAHeader(filepath.Join(d.OMG(), omg.OMAPath(t.ID))); err == nil {
			t.TrackNo = f.TrackNo()
			t.Year = f.Year()
			if f.ContentID != ([24]byte{}) {
				t.ContentID = f.ContentID
			}
		}
	}
	// Generation 7 (NW-S706F...) needs SonicStage's extended layout for full mode and cover art;
	// a database written by JSymphonic (basic layout) is upgraded on the next commit. Older
	// generations get the basic layout (the one JSymphonic writes for generations 4-7).
	db.Layout = prof.Layout
	return &Library{Dev: d, DB: db, Identity: id, Profile: prof}, nil
}

// ErrNoCovers is returned for cover operations on players that cannot show cover art.
var ErrNoCovers = errors.New("この機種はジャケットの表示に対応していません")

// NormalizeArtist checks an artist name against this player's width limit.
func (l *Library) NormalizeArtist(s string) (string, error) {
	return NormalizeArtistMax(s, l.Profile.ArtistMaxCols)
}

func readOMAHeader(p string) (*oma.File, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var h [10]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return nil, err
	}
	s := h[6:10]
	tagLen := 10 + (int(s[0]&0x7F)<<21 | int(s[1]&0x7F)<<14 | int(s[2]&0x7F)<<7 | int(s[3]&0x7F))
	buf := make([]byte, tagLen+0x60)
	copy(buf, h[:])
	n, err := io.ReadFull(f, buf[10:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return oma.Parse(buf[:10+n])
}

// Commit writes the DB files. Call after all OMA files have been written.
func (l *Library) Commit() error {
	// content IDs (OMA header + 05CIDLST): SonicStage writes them for every generation
	if err := l.ensureContentIDs(); err != nil {
		return err
	}
	if l.Profile.Covers {
		if err := l.fillAlbumThumbs(); err != nil {
			return err
		}
	}
	files, err := omg.Generate(l.DB)
	if err != nil {
		return err
	}
	if err := omg.WriteDir(l.Dev.OMG(), files); err != nil {
		return err
	}
	if l.DB.Layout == omg.LayoutExtended {
		// must be the last write: the player compares these times with the DB files
		return omg.WriteMountLog(l.Dev.OMG(), time.Now())
	}
	return nil
}

// ensureContentIDs gives every track a content ID, writing it into the OMA header when missing
// (tracks transferred by JSymphonic have none).
func (l *Library) ensureContentIDs() error {
	for _, t := range l.DB.SortedTracks() {
		if t.ContentID != ([24]byte{}) {
			continue
		}
		p := filepath.Join(l.Dev.OMG(), omg.OMAPath(t.ID))
		f, err := readOMAHeader(p)
		if err != nil {
			return fmt.Errorf("#%d: %w", t.ID, err)
		}
		if f.ContentID != ([24]byte{}) {
			t.ContentID = f.ContentID
			continue
		}
		id := oma.NewContentID()
		if err := patchFile(p, oma.ContentIDOffset(f.TagLen), id[:]); err != nil {
			return fmt.Errorf("#%d: %w", t.ID, err)
		}
		t.ContentID = id
	}
	return nil
}

func patchFile(p string, off int64, b []byte) error {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if _, err := f.WriteAt(b, off); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// AddOptions controls conversion.
type AddOptions struct {
	TranscodeKbps int    // MP3 bitrate when converting with PreferMP3 (default 320)
	AACKbps       int    // AAC bitrate when converting (default 320)
	PreferMP3     bool   // convert to MP3 instead of AAC
	TempDir       string // for ffmpeg output
	Artist        string // artist for every added file (Add only); "" means Unknown
	DryRun        bool
}

// AddResult describes what happened to one input file.
type AddResult struct {
	Src       string
	ID        int
	Title     string
	Converted bool
	Reason    string // what was done to the audio
	Stream    string
	Err       error
}

// Transfer modes.
const (
	ModeMP3Copy   = "mp3-copy"   // MP3 44.1 kHz, wrapped as is
	ModeAACCopy   = "aac-copy"   // AAC-LC 44.1 kHz, rewrapped as ADTS without re-encoding
	ModeAACEncode = "aac-encode" // anything else -> AAC-LC 320 kbps 44.1 kHz
	ModeMP3Encode = "mp3-encode" // anything else -> MP3 320 kbps 44.1 kHz (PreferMP3)
)

// PlanResult tells how a file will be transferred.
type PlanResult struct {
	Mode    string `json:"mode"`
	Convert bool   `json:"convert"`
	Reason  string `json:"reason"`
}

// Plan decides how src is transferred. The NW-S706F plays MP3 and AAC correctly only at 44.1 kHz
// (MP3 at 48 kHz plays slow and low, spec 4.2); AAC must be an ADTS stream (T6); it cannot play
// linear PCM or lossless formats other than ATRAC AL (T5), so those are encoded.
func Plan(in *media.Info, preferMP3 bool) PlanResult {
	return PlanFor(in, preferMP3, Profile{Gen: 7, AAC: true})
}

// PlanFor is Plan for a player generation: players without AAC get MP3 only.
func PlanFor(in *media.Info, preferMP3 bool, p Profile) PlanResult {
	if !p.AAC {
		preferMP3 = true
	}
	switch {
	case in.Codec == "mp3" && in.SampleRate == 44100:
		return PlanResult{Mode: ModeMP3Copy, Reason: "MP3 をそのまま転送"}
	case p.AAC && in.Codec == "aac" && in.SampleRate == 44100 && in.Channels <= 2 &&
		(in.Profile == "LC" || in.Profile == "") && in.BitRate <= 330000:
		return PlanResult{Mode: ModeAACCopy, Reason: "AAC をそのまま転送（劣化なし）"}
	}
	why := strings.ToUpper(in.Codec)
	if in.SampleRate != 44100 && (in.Codec == "mp3" || in.Codec == "aac") {
		why = fmt.Sprintf("%s %.1fkHz", why, float64(in.SampleRate)/1000)
	} else if in.Codec == "aac" && in.Profile != "" && in.Profile != "LC" {
		why = "AAC " + in.Profile
	}
	if media.LosslessCodecs[in.Codec] {
		why += "（ロスレスは非対応）"
	} else if !p.AAC && in.Codec == "aac" {
		why += "（この機種は MP3 のみ）"
	}
	if preferMP3 {
		return PlanResult{Mode: ModeMP3Encode, Convert: true, Reason: why + " → MP3 320kbps"}
	}
	return PlanResult{Mode: ModeAACEncode, Convert: true, Reason: why + " → AAC 320kbps"}
}

// Add transfers files to the device and updates the model (call Commit afterwards).
func (l *Library) Add(ctx context.Context, srcs []string, opt AddOptions, progress func(AddResult)) []AddResult {
	artist, err := l.NormalizeArtist(opt.Artist)
	var results []AddResult
	for _, src := range srcs {
		r := AddResult{Src: src, Err: err}
		if err == nil {
			r = l.addOne(ctx, AddItem{Src: src, Artist: artist}, opt)
		}
		results = append(results, r)
		if progress != nil {
			progress(r)
		}
	}
	return results
}

func (l *Library) addOne(ctx context.Context, it AddItem, opt AddOptions) (r AddResult) {
	if opt.TranscodeKbps == 0 {
		opt.TranscodeKbps = 320
	}
	if opt.AACKbps == 0 {
		opt.AACKbps = 320
	}
	r.Src = it.Src
	in, err := media.Probe(ctx, it.Src)
	if err != nil {
		r.Err = err
		return
	}
	plan := PlanFor(in, opt.PreferMP3, l.Profile)
	if plan.Mode == ModeAACCopy || plan.Mode == ModeAACEncode {
		return l.addAAC(ctx, it, in, opt, plan)
	}
	r.Converted, r.Reason = plan.Convert, plan.Reason
	audioPath := it.Src
	if plan.Mode == ModeMP3Encode {
		tmp, err := os.CreateTemp(opt.TempDir, "wmu-*.mp3")
		if err != nil {
			r.Err = err
			return
		}
		tmp.Close()
		defer os.Remove(tmp.Name())
		if err := media.TranscodeMP3(ctx, it.Src, tmp.Name(), opt.TranscodeKbps, in.Channels); err != nil {
			r.Err = err
			return
		}
		audioPath = tmp.Name()
	}
	raw, err := os.ReadFile(audioPath)
	if err != nil {
		r.Err = err
		return
	}
	mp3, err := oma.ScanMP3(raw)
	if err != nil {
		r.Err = err
		return
	}
	if mp3.SampleRate != 44100 || mp3.VersionBits != 3 {
		r.Err = fmt.Errorf("変換後も 44.1kHz MPEG1 になっていません: %s", mp3)
		return
	}
	r.Stream = mp3.String()
	var spec [12]byte
	be32(spec[0:], mp3.LengthMs)
	be32(spec[4:], uint32(mp3.Frames))
	return l.store(it, in, opt, r, mp3.Props(), spec, mp3.LengthMs, mp3.Audio)
}

func be32(b []byte, v uint32) { b[0], b[1], b[2], b[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v) }

// store writes the OMA file for an encoded stream and adds the track to the model.
func (l *Library) store(it AddItem, in *media.Info, opt AddOptions, r AddResult, props [4]byte, spec [12]byte, lengthMs uint32, audio []byte) AddResult {
	meta := oma.Meta{
		Title: in.Tag("title"), Artist: it.Artist, Album: in.Tag("album"), Genre: in.Tag("genre"),
		TrackNo: in.TrackNo(), Year: in.Year(), Transferred: time.Now(), ContentID: oma.NewContentID(),
	}
	if it.Title != nil {
		meta.Title = *it.Title
	}
	if it.Album != nil {
		meta.Album = *it.Album
	}
	if it.Genre != nil {
		meta.Genre = *it.Genre
	}
	if it.TrackNo != nil {
		meta.TrackNo = *it.TrackNo
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSuffix(filepath.Base(it.Src), filepath.Ext(it.Src))
	}
	meta.Title = omg.TruncateUnits(meta.Title, omg.MaxTextUnits)
	r.Title = meta.Title

	id, err := l.DB.FreeID()
	if err != nil {
		r.Err = err
		return r
	}
	r.ID = id
	if opt.DryRun {
		l.DB.Tracks[id] = &omg.Track{ID: id} // reserve the ID for the rest of the dry run
		return r
	}
	if err := writeAtomic(filepath.Join(l.Dev.OMG(), omg.OMAPath(id)), oma.Wrap(meta, props, spec, lengthMs, audio)); err != nil {
		r.Err = err
		return r
	}
	l.DB.Tracks[id] = &omg.Track{
		ID: id, Title: meta.Title, Artist: meta.Artist, Album: meta.Album, Genre: meta.Genre,
		TrackNo: meta.TrackNo, LengthMs: lengthMs, Protect: omg.ProtectNone, Props: props,
		Year: meta.Year, ContentID: meta.ContentID,
	}
	return r
}

func writeAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".wmu"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// RollbackOMA deletes OMA files written by Add whose DB update failed.
func (l *Library) RollbackOMA(results []AddResult) {
	for _, r := range results {
		if r.Err == nil && r.ID != 0 {
			os.Remove(filepath.Join(l.Dev.OMG(), omg.OMAPath(r.ID)))
			delete(l.DB.Tracks, r.ID)
		}
	}
}

// Remove deletes tracks: the DB is rewritten first, then the OMA files are deleted,
// so an interruption never leaves the DB pointing at missing files.
// When staged, the tracks leave the model only; ApplyStaged and DeleteOMA finish the job.
func (l *Library) Remove(ids []int) error {
	for _, id := range ids {
		if _, ok := l.DB.Tracks[id]; !ok {
			return fmt.Errorf("曲ID %d はありません", id)
		}
	}
	for _, id := range ids {
		delete(l.DB.Tracks, id)
	}
	l.DB.RemoveFromPlaylists(ids...)
	if l.stage != nil {
		for _, id := range ids {
			l.stage.removed[id] = true
		}
		return nil
	}
	if err := l.Commit(); err != nil {
		return err
	}
	return l.DeleteOMA(ids)
}

// DeleteOMA deletes the OMA files of removed tracks (after the DB no longer lists them).
func (l *Library) DeleteOMA(ids []int) error {
	var errs []error
	for _, id := range ids {
		p := filepath.Join(l.Dev.OMG(), omg.OMAPath(id))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// TagEdit holds the fields to change; nil fields are left as they are.
type TagEdit struct {
	Title, Artist, Album, Genre *string
	TrackNo                     *int
}

// SetTags updates a track's text fields in both the OMA ea3 tag and the model (staged: the model only).
// Call Commit afterwards to rewrite the DB.
func (l *Library) SetTags(id int, e TagEdit) error {
	t, ok := l.DB.Tracks[id]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", id)
	}
	if e.Artist != nil {
		a, err := l.NormalizeArtist(*e.Artist)
		if err != nil {
			return err
		}
		e.Artist = &a
	}
	if l.stage != nil {
		l.stage.tags[id] = true
	} else if err := l.rewriteTag(id, func(fs []oma.Frame) []oma.Frame { return editFrames(fs, e) }); err != nil {
		return err
	}
	trunc := func(s string) string { return omg.TruncateUnits(s, omg.MaxTextUnits) }
	if e.Title != nil {
		t.Title = trunc(*e.Title)
	}
	if e.Artist != nil {
		t.Artist = trunc(*e.Artist)
	}
	if e.Album != nil {
		t.Album = trunc(*e.Album)
	}
	if e.Genre != nil {
		t.Genre = trunc(*e.Genre)
	}
	if e.TrackNo != nil {
		t.TrackNo = *e.TrackNo
	}
	return nil
}

// editFrames applies a TagEdit to the frames of an ea3 tag.
func editFrames(fs []oma.Frame, e TagEdit) []oma.Frame {
	set := map[string]*string{"TIT2": e.Title, "TPE1": e.Artist, "TALB": e.Album, "TCON": e.Genre}
	frames := make([]oma.Frame, 0, len(fs)+4)
	seen := map[string]bool{}
	for _, fr := range fs {
		if fr.ID == "TXXX" && e.TrackNo != nil && oma.TXXXDesc(fr.Body) == "OMG_TRACK" {
			continue // rewritten below
		}
		if v, ok := set[fr.ID]; ok && v != nil {
			frames = append(frames, oma.TextFrame(fr.ID, *v))
			seen[fr.ID] = true
			continue
		}
		frames = append(frames, fr)
	}
	for _, id := range []string{"TIT2", "TPE1", "TALB", "TCON"} {
		if v := set[id]; v != nil && !seen[id] {
			frames = append(frames, oma.TextFrame(id, *v))
		}
	}
	if e.TrackNo != nil {
		frames = append(frames, oma.TXXXFrame("OMG_TRACK", strconv.Itoa(*e.TrackNo)))
	}
	return frames
}
