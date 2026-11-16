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
	return db, nil
}
