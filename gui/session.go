package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/Tatsubooom/WM-Uploader/internal/core"
	"github.com/Tatsubooom/WM-Uploader/internal/device"
)

// session is the opened player with the edits collected since it was read. Nothing is written to
// the player until Transfer (the "Walkman に反映" button): the edits change only this model.
type session struct {
	drive, serial string
	lib           *core.Library
	changes       []string // what was changed, for the UI
}

// openSession returns the session for drive, reading the player again when there is none, it is
// another player, or reload is set (the collected edits are then dropped).
// The caller holds a.mu.
func (a *App) openSession(drive string, reload bool) (*session, error) {
	d, err := device.Open(drive)
	if err != nil {
		return nil, err
	}
	if s := a.sess; s != nil && !reload && s.drive == d.Root && s.serial == d.ID() {
		return s, nil
	}
	lib, err := core.Open(d)
	if err != nil {
		a.sess = nil
		return nil, err
	}
	lib.Stage()
	a.sess = &session{drive: d.Root, serial: d.ID(), lib: lib}
	return a.sess, nil
}

// stage applies an edit to the session's model; f returns what it changed (for the list of
// changes; "" = not listed). On error the model is left as it was.
func (a *App) stage(drive string, f func(*core.Library) (string, error)) error {
	if a.busy.Load() {
		return errors.New("別の処理を実行中です")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.openSession(drive, false)
	if err != nil {
		return err
	}
	restore := s.lib.Checkpoint()
	what, err := f(s.lib)
	if err != nil {
		restore()
		return err
	}
	if what != "" {
		s.changes = append(s.changes, what)
	}
	return nil
}

// DiscardChanges drops the edits not yet written and reads the player again.
func (a *App) DiscardChanges(drive string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, err := a.openSession(drive, true)
	return err
}

func trackLabel(l *core.Library, id int) string {
	if t := l.DB.Tracks[id]; t != nil {
		return "「" + t.Title + "」"
	}
	return fmt.Sprintf("#%d", id)
}

func albumLabel(l *core.Library, id int) string {
	if t := l.DB.Tracks[id]; t != nil {
		if t.Album == "" {
			return "「Unknown Album」"
		}
		return "「" + t.Album + "」"
	}
	return fmt.Sprintf("#%d のアルバム", id)
}

func countLabel(l *core.Library, ids []int) string {
	if len(ids) == 1 {
		return trackLabel(l, ids[0])
	}
	return fmt.Sprintf("%d 曲", len(ids))
}

// beforeClose asks before closing the window when edits have not been written to the player.
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	n := 0
	if a.sess != nil {
		n = len(a.sess.changes)
	}
	a.mu.Unlock()
	if n == 0 && !a.busy.Load() {
		return false
	}
	msg := fmt.Sprintf("Walkman に書き込んでいない変更が %d 件あります。閉じると変更は失われます。閉じますか？（はい = 閉じる）", n)
	if a.busy.Load() {
		msg = "Walkman に書き込んでいる途中です。今閉じるとデータベースが壊れるおそれがあります。閉じますか？（はい = 閉じる）"
	}
	res, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type: runtime.QuestionDialog, Title: "WM-Uploader", Message: msg,
		Buttons: []string{"閉じる", "キャンセル"}, DefaultButton: "キャンセル", CancelButton: "キャンセル",
	})
	// Windows shows Yes / No buttons and returns "Yes" / "No" whatever the labels
	return err == nil && res != "閉じる" && res != "Yes"
}
