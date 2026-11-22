package core

import (
	"fmt"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Song mode: the GUI manages tracks one by one and groups them with playlists. Every track is its
// own album on the player, because the player shows the album picture, not the one embedded in the
// track (spec §9, 2026-11-22): only a one-track album can have a cover of its own.

// SongAlbum returns the album name for a track that is its own album: its title, made unique
// among the other albums of the artist (" (2)", " (3)", ...). id is the track itself (0 for a new
// track); taken holds album keys already given out in the same batch.
func (l *Library) SongAlbum(id int, title, artist string, taken map[string]bool) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Unknown"
	}
	used := map[string]bool{}
	for _, t := range l.DB.Tracks {
		if t.ID != id {
			used[t.AlbumKey()] = true
		}
	}
	for n := 1; ; n++ {
		name := title
		if n > 1 {
			suffix := fmt.Sprintf(" (%d)", n)
			name = omg.TruncateUnits(title, omg.MaxTextUnits-len(suffix)) + suffix
		} else {
			name = omg.TruncateUnits(name, omg.MaxTextUnits)
		}
		key := omg.AlbumKey(artist, name)
		if !used[key] && !taken[key] {
			if taken != nil {
				taken[key] = true
			}
			return name
		}
	}
}

// SongEdit changes one track. Cover sets its cover (nil keeps it), ClearCover removes it.
type SongEdit struct {
	ID         int
	Title      string
	Artist     string
	Cover      []byte
	ClearCover bool
}

// EditSong changes a track's title, artist and cover. The track becomes an album of its own
// (named after its title) so that it can have its own cover. Call Commit afterwards.
func (l *Library) EditSong(e SongEdit) error {
	t, ok := l.DB.Tracks[e.ID]
	if !ok {
		return fmt.Errorf("曲ID %d はありません", e.ID)
	}
	if e.Cover != nil && !l.Profile.Covers {
		return ErrNoCovers
	}
	artist, err := l.NormalizeArtist(e.Artist)
	if err != nil {
		return err
	}
	title := strings.TrimSpace(e.Title)
	if title == "" {
		title = t.Title
	}
	oldKey := t.AlbumKey()
	shared := len(l.albumTracks(oldKey)) > 1
	album := t.Album
	if shared || omg.AlbumKey(artist, album) != oldKey || album != t.Title || title != t.Title {
		album = l.SongAlbum(e.ID, title, artist, nil)
	}
	oldPics, hadPics := l.DB.AlbumPics[oldKey]
	one := 1
	if err := l.SetTags(e.ID, TagEdit{Title: &title, Artist: &artist, Album: &album, TrackNo: &one}); err != nil {
		return err
	}
	newKey := l.DB.Tracks[e.ID].AlbumKey()
	switch {
	case e.Cover != nil:
		return l.SetAlbumCover(e.ID, e.Cover)
	case e.ClearCover:
		if err := l.SetTrackCover(e.ID, nil); err != nil {
			return err
		}
		delete(l.DB.AlbumPics, newKey)
	case hadPics && !shared && newKey != oldKey:
		l.DB.AlbumPics[newKey] = oldPics // renamed: keep its thumbnails
	}
	// a track leaving a shared album gets its thumbnails from its own embedded cover in Commit
	return nil
}

// GroupedTracks counts the tracks that share an album with other tracks.
func (l *Library) GroupedTracks() int {
	n := map[string]int{}
	for _, t := range l.DB.Tracks {
		n[t.AlbumKey()]++
	}
	c := 0
	for _, v := range n {
		if v > 1 {
			c += v
		}
	}
	return c
}

// SplitAlbums makes every track that shares an album an album of its own and turns each such
// album into a playlist with the same name and track order (unless an identical playlist exists).
// Each track keeps its embedded cover, which becomes its album picture. Returns the number of
// playlists made. Call Commit afterwards.
func (l *Library) SplitAlbums() (int, error) {
	groups := map[string][]*omg.Track{}
	var keys []string
	for _, t := range l.DB.SortedTracks() {
		k := t.AlbumKey()
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], t)
	}
	made := 0
	taken := map[string]bool{}
	for _, k := range keys {
		if len(groups[k]) < 2 {
			continue
		}
		ts := l.albumTracks(k)
		name := ts[0].Album
		if strings.TrimSpace(name) == "" {
			name = "Unknown Album"
		}
		var ids []int
		for _, t := range ts {
			ids = append(ids, t.ID)
		}
		if !l.hasPlaylist(name, ids) {
			if _, err := l.CreatePlaylist(name, ids); err != nil {
				return made, err
			}
			made++
		}
		delete(l.DB.AlbumPics, k)
		for _, t := range ts {
			album := l.SongAlbum(t.ID, t.Title, t.Artist, taken)
			one := 1
			if err := l.SetTags(t.ID, TagEdit{Album: &album, TrackNo: &one}); err != nil {
				return made, err
			}
		}
	}
	return made, nil
}

func (l *Library) hasPlaylist(name string, ids []int) bool {
	for _, p := range l.DB.Playlists {
		if p.Name == name && len(p.Tracks) == len(ids) {
			same := true
			for i := range ids {
				if p.Tracks[i] != ids[i] {
					same = false
					break
				}
			}
			if same {
				return true
			}
		}
	}
	return false
}
