package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

func TestCheckFits(t *testing.T) {
	db := omg.NewDB()
	db.Layout = omg.LayoutExtended
	for id := 1; id <= 1500; id++ {
		db.Tracks[id] = &omg.Track{ID: id, Artist: "A", Album: fmt.Sprint("al", id), LengthMs: 1000}
	}
	l := &Library{DB: db}
	item := func(album string) AddItem { return AddItem{Artist: "B", Album: &album} }
	if err := l.CheckFits([]AddItem{item("x"), item("y")}); err != nil {
		t.Fatalf("small add: %v", err)
	}
	var many []AddItem
	for i := 0; i < 600; i++ {
		many = append(many, item(fmt.Sprint("new", i)))
	}
	if err := l.CheckFits(many); !errors.Is(err, ErrTooManyGroups) {
		t.Fatalf("2100 albums: %v", err)
	}
	if len(db.Tracks) != 1500 {
		t.Fatal("CheckFits changed the library")
	}
}
