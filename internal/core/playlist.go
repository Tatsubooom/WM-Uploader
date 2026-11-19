package core

import (
	"fmt"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// PlaylistInfo is a playlist as shown to the user. Index is its position (0-based).
type PlaylistInfo struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Tracks   []int  `json:"tracks"`
	LengthMs uint32 `json:"lengthMs"`
}

// Playlists lists the playlists in display order.
func (l *Library) Playlists() []PlaylistInfo {
	out := []PlaylistInfo{}
	for i, p := range l.DB.Playlists {
		pi := PlaylistInfo{Index: i, Name: p.Name, Tracks: append([]int{}, p.Tracks...)}
		for _, id := range p.Tracks {
			if t := l.DB.Tracks[id]; t != nil {
				pi.LengthMs += t.LengthMs
			}
		}
		out = append(out, pi)
	}
	return out
}

func playlistName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("プレイリスト名を入力してください")
	}
	if omg.TruncateUnits(name, omg.MaxTextUnits) != name {
		return "", fmt.Errorf("プレイリスト名が長すぎます（%d 文字まで）", omg.MaxTextUnits)
	}
	return name, nil
}

func (l *Library) playlist(i int) (*omg.Playlist, error) {
	if i < 0 || i >= len(l.DB.Playlists) {
		return nil, fmt.Errorf("プレイリスト %d はありません", i+1)
	}
	return l.DB.Playlists[i], nil
}

func (l *Library) checkTracks(ids []int) error {
	for _, id := range ids {
		if l.DB.Tracks[id] == nil {
			return fmt.Errorf("曲ID %d はありません", id)
		}
	}
	return nil
}

// CreatePlaylist appends a playlist and returns its index. Call Commit afterwards.
func (l *Library) CreatePlaylist(name string, ids []int) (int, error) {
	name, err := playlistName(name)
	if err != nil {
		return 0, err
	}
	if err := l.checkTracks(ids); err != nil {
		return 0, err
	}
	l.DB.Playlists = append(l.DB.Playlists, &omg.Playlist{Name: name, Tracks: dedupe(nil, ids)})
	return len(l.DB.Playlists) - 1, nil
}

// RenamePlaylist changes a playlist's name. Call Commit afterwards.
func (l *Library) RenamePlaylist(i int, name string) error {
	p, err := l.playlist(i)
	if err != nil {
		return err
	}
	if p.Name, err = playlistName(name); err != nil {
		return err
	}
	return nil
}

// DeletePlaylist removes a playlist (the tracks stay on the device). Call Commit afterwards.
func (l *Library) DeletePlaylist(i int) error {
	if _, err := l.playlist(i); err != nil {
		return err
	}
	l.DB.Playlists = append(l.DB.Playlists[:i], l.DB.Playlists[i+1:]...)
	return nil
}

// AddToPlaylist appends tracks (ones already in the playlist are skipped). Call Commit afterwards.
func (l *Library) AddToPlaylist(i int, ids []int) error {
	p, err := l.playlist(i)
	if err != nil {
		return err
	}
	if err := l.checkTracks(ids); err != nil {
		return err
	}
	p.Tracks = dedupe(p.Tracks, ids)
	return nil
}

// SetPlaylistTracks replaces the tracks and their order. Call Commit afterwards.
func (l *Library) SetPlaylistTracks(i int, ids []int) error {
	p, err := l.playlist(i)
	if err != nil {
		return err
	}
	if err := l.checkTracks(ids); err != nil {
		return err
	}
	p.Tracks = dedupe(nil, ids)
	return nil
}

// MovePlaylist moves playlist i to position to. Call Commit afterwards.
func (l *Library) MovePlaylist(i, to int) error {
	p, err := l.playlist(i)
	if err != nil {
		return err
	}
	if to < 0 || to >= len(l.DB.Playlists) {
		return fmt.Errorf("移動先が不正です")
	}
	ps := append(l.DB.Playlists[:i:i], l.DB.Playlists[i+1:]...)
	ps = append(ps[:to], append([]*omg.Playlist{p}, ps[to:]...)...)
	l.DB.Playlists = ps
	return nil
}

// dedupe appends ids to base, skipping IDs already present.
func dedupe(base, ids []int) []int {
	seen := map[int]bool{}
	out := append([]int{}, base...)
	for _, id := range out {
		seen[id] = true
	}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
