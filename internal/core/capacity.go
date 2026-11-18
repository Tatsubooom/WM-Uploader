package core

import (
	"errors"
	"strings"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// ErrTooManyGroups is returned when the database would not fit the player's trees
// (2048 groups per tree; tree 33 holds 74 initials + artists + albums).
var ErrTooManyGroups = errors.New("アルバムとアーティストが多すぎて、Walkman のデータベースに入りません（一覧ごとに 2048 グループまで。目安はアルバム数＋アーティスト数が 1970 まで）。転送する曲を減らしてください")

// CheckFits tells, before anything is copied, whether the database can hold the current tracks
// plus the items. Items without an album override count as "Unknown Album".
func (l *Library) CheckFits(items []AddItem) error {
	db := *l.DB
	db.Tracks = make(map[int]*omg.Track, len(l.DB.Tracks)+len(items))
	for id, t := range l.DB.Tracks {
		db.Tracks[id] = t
	}
	for _, it := range items {
		id, err := db.FreeID()
		if err != nil {
			return errors.New("曲数が上限（65535 曲）に達しています")
		}
		t := &omg.Track{ID: id, Artist: it.Artist, Protect: omg.ProtectNone}
		if it.Title != nil {
			t.Title = *it.Title
		}
		if it.Album != nil {
			t.Album = *it.Album
		}
		if it.Genre != nil {
			t.Genre = *it.Genre
		}
		db.Tracks[id] = t
	}
	if _, err := omg.Generate(&db); err != nil {
		if strings.Contains(err.Error(), "groups") {
			return ErrTooManyGroups
		}
		return err
	}
	return nil
}
