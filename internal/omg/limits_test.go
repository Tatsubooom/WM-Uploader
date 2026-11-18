package omg

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func bigDB(tracks, albums, artists int) *DB {
	db := NewDB()
	db.Layout = LayoutExtended
	for id := 1; id <= tracks; id++ {
		al := (id - 1) % albums
		db.Tracks[id] = &Track{ID: id, Title: fmt.Sprintf("t%d", id), Artist: fmt.Sprintf("a%d", al%artists),
			Album: fmt.Sprintf("al%d", al), LengthMs: 1000, Protect: ProtectNone, Props: [4]byte{3, 0x80, 0xDD, 0x10}}
	}
	return db
}

// T7 (offline part): many tracks are fine; the limit is 2048 groups per tree.
func TestLimits(t *testing.T) {
	start := time.Now()
	if _, err := Generate(bigDB(8000, 1000, 300)); err != nil {
		t.Fatalf("8000 tracks / 1000 albums: %v", err)
	}
	t.Logf("8000 tracks: %v", time.Since(start))

	// tree 33 (initial -> artist -> album) holds 74 + artists + albums groups: the first to overflow
	if _, err := Generate(bigDB(4000, 1700, 300)); err == nil || !strings.Contains(err.Error(), "groups") {
		t.Errorf("1700 albums + 300 artists should exceed tree 33: %v", err)
	}
	if _, err := Generate(bigDB(4000, 1650, 300)); err != nil {
		t.Errorf("1650 albums + 300 artists should fit: %v", err)
	}
}
