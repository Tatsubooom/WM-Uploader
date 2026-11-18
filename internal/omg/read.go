package omg

import (
	"fmt"
	"os"
)

// ReadFile reads a DB file by name from dir, ignoring case.
func ReadFile(dir, name string) ([]byte, error) {
	return os.ReadFile(existingName(dir, name))
}

// Read loads the track list from an OMGAUDIO folder (04CNTINF.DAT).
// A missing 04CNTINF.DAT yields an empty database. Track numbers are not stored
// in the DB; callers fill Track.TrackNo from the OMA files if they need them.
func Read(dir string) (*DB, error) {
	db := NewDB()
	if g, err := ReadFile(dir, FileGTRLST); err == nil {
		if t, err := ParseTable(g); err == nil && t.Class("SYSB") != nil {
			db.SysbAux = t.Class("SYSB").Aux1
		}
	}
	b, err := ReadFile(dir, FileCNTINF)
	if os.IsNotExist(err) {
		return db, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := ParseTable(b)
	if err != nil {
		return nil, err
	}
	if t.Magic != "CNIF" {
		return nil, fmt.Errorf("omg: %s: unexpected magic %q", FileCNTINF, t.Magic)
	}
	c := t.Class("CNFB")
	if c == nil {
		return nil, fmt.Errorf("omg: %s: no CNFB class", FileCNTINF)
	}
	for i, e := range c.Elements {
		h, frames := decodeRecord(e)
		protect := be.Uint16(h.Pre[2:])
		var props [4]byte
		copy(props[:], h.Pre[4:])
		if protect == 0 && props == [4]byte{} && h.Key == 0 {
			continue // unused slot
		}
		tr := &Track{ID: i + 1, LengthMs: h.Key, Protect: protect, Props: props}
		for _, f := range frames {
			switch f.ID {
			case "TIT2":
				tr.Title = f.Text
			case "TPE1":
				tr.Artist = f.Text
			case "TALB":
				tr.Album = f.Text
			case "TCON":
				tr.Genre = f.Text
			}
		}
		db.Tracks[tr.ID] = tr
	}
	readAlbumPics(dir, db)
	readPlaylists(dir, db)
	readExtended(dir, db)
	return db, nil
}

// readAlbumPics loads PICP / PIC0 from 03GINF01.DAT (missing or malformed files are ignored).
func readAlbumPics(dir string, db *DB) {
	b, err := ReadFile(dir, ginfFile(0x01))
	if err != nil {
		return
	}
	t, err := ParseTable(b)
	if err != nil || t.Class("GPFB") == nil {
		return
	}
	for _, e := range t.Class("GPFB").Elements {
		_, frames := decodeRecord(e)
		var album, artist string
		var p GroupPics
		for _, f := range frames {
			switch f.ID {
			case "TIT2":
				album = f.Text
			case "TPE1":
				artist = f.Text
			case "PICP":
				p.PICP = f.Text
			case "PIC0":
				p.PIC0 = f.Text
			}
		}
		if p != (GroupPics{}) {
			db.AlbumPics[AlbumKey(artist, album)] = p
		}
	}
}

// readExtended detects the layout and loads what the extended layout keeps across rewrites:
// content IDs (05CIDLST), the player's trees and the A_WM elements.
func readExtended(dir string, db *DB) {
	if b, err := ReadFile(dir, FileCIDLST); err == nil {
		if t, err := ParseTable(b); err == nil && t.Class("CILB") != nil {
			for i, e := range t.Class("CILB").Elements {
				if tr := db.Tracks[i+1]; tr != nil && len(e) >= 24 {
					copy(tr.ContentID[:], e[:24])
				}
			}
		}
	}
	g, err := ReadFile(dir, FileGTRLST)
	if err != nil {
		return
	}
	t, err := ParseTable(g)
	if err != nil || t.Class("GTLB") == nil || t.Class("GTLB").Aux1 != uint32(len(extTrees)) {
		return
	}
	db.Layout = LayoutExtended
	for _, id := range keptTreeIDs {
		tree, err1 := ReadFile(dir, treeFile(id))
		ginf, err2 := ReadFile(dir, ginfFile(id))
		if err1 == nil && err2 == nil {
			db.Kept[id] = [2][]byte{tree, ginf}
		}
	}
	awm := existingName(dir, DirAWM)
	for _, f := range []struct {
		name string
		size int
		dst  map[[24]byte][]byte
	}{{FileExInfo, exInfoSize, db.ExInfo}, {FileExMeta, exMetaSize, db.ExMeta}} {
		b, err := ReadFile(awm, f.name)
		if err != nil {
			continue
		}
		t, err := ParseTable(b)
		if err != nil || len(t.Classes) != 1 || t.Classes[0].Size != f.size {
			continue
		}
		for _, e := range t.Classes[0].Elements {
			var id [24]byte
			copy(id[:], e)
			if id != ([24]byte{}) {
				f.dst[id] = e
			}
		}
	}
}

// IsExtendedDir reports whether the OMGAUDIO folder holds SonicStage's extended layout
// (21 declared trees), which only the 2006-2007 players (generation 7) use.
func IsExtendedDir(dir string) bool {
	g, err := ReadFile(dir, FileGTRLST)
	if err != nil {
		return false
	}
	t, err := ParseTable(g)
	return err == nil && t.Class("GTLB") != nil && t.Class("GTLB").Aux1 == uint32(len(extTrees))
}
