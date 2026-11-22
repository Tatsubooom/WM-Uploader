package core

import (
	"fmt"
	"maps"

	"github.com/Tatsubooom/WM-Uploader/internal/oma"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Staging: the GUI collects edits of tracks already on the device (tags, album moves, covers,
// removals, playlists) in memory and writes them together with the next transfer. Writing every
// edit at once is slow and wears out the player's flash memory.
//
// While staged, SetTags / SetTrackCover / SetAlbumThumbs / Remove change only the model;
// ApplyStaged writes the OMA files (one rewrite per track) and the thumbnails, then
// Commit writes the DB and DeleteOMA deletes the files of removed tracks.

type staged struct {
	tags    map[int]bool   // tracks whose tag fields changed in the model
	covers  map[int][]byte // track ID -> 200px cover JPEG; nil removes the cover
	thumbs  map[int][]byte // track ID -> picture for the thumbnails of its album
	removed map[int]bool
}

// pendingPic marks an album whose thumbnails are staged (shown as "has a cover").
const pendingPic = "pending"

// Stage starts collecting edits in memory.
func (l *Library) Stage() {
	l.stage = &staged{tags: map[int]bool{}, covers: map[int][]byte{}, thumbs: map[int][]byte{}, removed: map[int]bool{}}
}

// Staged tells whether edits are being collected.
func (l *Library) Staged() bool { return l.stage != nil }

// Checkpoint saves the model and the staged edits; calling the returned function restores them.
// Used to undo an edit that fails halfway.
func (l *Library) Checkpoint() (restore func()) {
	tracks := make(map[int]omg.Track, len(l.DB.Tracks))
	for id, t := range l.DB.Tracks {
		tracks[id] = *t
	}
	pics := maps.Clone(l.DB.AlbumPics)
	var pls []omg.Playlist
	for _, p := range l.DB.Playlists {
		c := *p
		c.Tracks = append([]int(nil), p.Tracks...)
		pls = append(pls, c)
	}
	var st *staged
	if l.stage != nil {
		st = &staged{tags: maps.Clone(l.stage.tags), covers: maps.Clone(l.stage.covers),
			thumbs: maps.Clone(l.stage.thumbs), removed: maps.Clone(l.stage.removed)}
	}
	return func() {
		l.DB.Tracks = make(map[int]*omg.Track, len(tracks))
		for id, t := range tracks {
			l.DB.Tracks[id] = &t
		}
		l.DB.AlbumPics = pics
		l.DB.Playlists = nil
		for i := range pls {
			p := pls[i]
			l.DB.Playlists = append(l.DB.Playlists, &p)
		}
		l.stage = st
	}
}

// ApplyStaged writes the staged edits of the tracks still on the device (each OMA file is rewritten
// at most once) and the staged album thumbnails, and stops staging. It returns the removed track
// IDs: they are reserved so that new tracks do not reuse them, and their files must be deleted
// with DeleteOMA after Commit.
func (l *Library) ApplyStaged() (removed []int, err error) {
	st := l.stage
	if st == nil {
		return nil, nil
	}
	l.stage = nil
	ids := map[int]bool{}
	for id := range st.tags {
		ids[id] = true
	}
	for id := range st.covers {
		ids[id] = true
	}
	for _, t := range l.DB.SortedTracks() {
		if !ids[t.ID] {
			continue
		}
		var e TagEdit
		if st.tags[t.ID] {
			title, artist, album, genre, no := t.Title, t.Artist, t.Album, t.Genre, t.TrackNo
			e = TagEdit{Title: &title, Artist: &artist, Album: &album, Genre: &genre, TrackNo: &no}
		}
		jpg, setCover := st.covers[t.ID]
		if err := l.rewriteTag(t.ID, func(fs []oma.Frame) []oma.Frame {
			fs = editFrames(fs, e)
			if setCover {
				fs = oma.WithCover(fs, jpg)
			}
			return fs
		}); err != nil {
			return nil, fmt.Errorf("#%d: %w", t.ID, err)
		}
	}
	for id, src := range st.thumbs {
		// only when the track's album still waits for these thumbnails (it may have been moved
		// into another album since; an album left with the marker gets its thumbnails from its
		// tracks' covers in Commit)
		if t, ok := l.DB.Tracks[id]; ok && l.DB.AlbumPics[t.AlbumKey()].PICP == pendingPic {
			if err := l.SetAlbumThumbs(id, src); err != nil {
				return nil, err
			}
		}
	}
	for k, p := range l.DB.AlbumPics {
		if p.PICP == pendingPic {
			delete(l.DB.AlbumPics, k) // the album's tracks were removed or moved
		}
	}
	for id := range st.removed {
		removed = append(removed, id)
	}
	if len(removed) > 0 {
		if l.DB.Reserved == nil {
			l.DB.Reserved = map[int]bool{}
		}
		for _, id := range removed {
			l.DB.Reserved[id] = true
		}
	}
	return removed, nil
}
