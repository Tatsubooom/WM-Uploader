package device

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Model is a known player: USB product ID -> name and database generation.
// Generations follow JSymphonic's numbering. Product IDs are from asivery/networkwm-js
// (src/devices.ts) and the linux-usb.org ID list; several are marked "untested" there.
type Model struct {
	PID  uint16
	Name string
	// Gen is the generation; 0 = unknown. KeyGen, if set, is the generation to use instead when a
	// DvID.DAT key file is present (one PID is shared by a generation-3 and a generation-4 model).
	Gen, KeyGen int
}

var knownModels = []Model{
	{PID: 0x01AD, Name: "NW-HD1 / HD2", Gen: 0},
	{PID: 0x0210, Name: "NW-HD3", Gen: 3},
	{PID: 0x0233, Name: "NW-HD5", Gen: 3},
	{PID: 0x01FB, Name: "NW-E20x / E30x", Gen: 3},
	{PID: 0x027C, Name: "NW-A60x / NW-E50x", Gen: 4, KeyGen: 3},
	{PID: 0x026A, Name: "NW-A1000 / A1200", Gen: 4},
	{PID: 0x0269, Name: "NW-A3000", Gen: 4},
	{PID: 0x02C4, Name: "NW-E00x", Gen: 5},
	{PID: 0x02E4, Name: "NW-S20xF", Gen: 6},
	{PID: 0x02E3, Name: "NW-S70xF", Gen: 7}, // confirmed with an NW-S706F (2026-11-20)
	{PID: 0x02ED, Name: "NW-A80x", Gen: 7},
	{PID: 0x032A, Name: "NW-A91x", Gen: 7},
	{PID: 0x0358, Name: "NW-E02xF", Gen: 0},
	{PID: 0x03C6, Name: "NW-E04x", Gen: 0},
	{PID: 0x04C8, Name: "NW-S75x", Gen: 0},
}

// LookupModel returns the known model for a Sony product ID.
func LookupModel(vid, pid uint16) (Model, bool) {
	if vid != SonyVID {
		return Model{}, false
	}
	for _, m := range knownModels {
		if m.PID == pid {
			return m, true
		}
	}
	return Model{}, false
}

// HasKeyFile reports whether the device has a DvID.DAT key file (generation 3 and older need one).
func (d *Device) HasKeyFile() bool {
	for _, dir := range []string{"", "OMGAUDIO", "MP3FM"} {
		ents, err := os.ReadDir(filepath.Join(d.Root, dir))
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() && (e.Name() == "DvID.DAT" || e.Name() == "DvID.dat" || e.Name() == "DVID.DAT" || e.Name() == "dvid.dat") {
				return true
			}
		}
	}
	return false
}

// ---- generation chosen by the user, remembered per volume serial ----

var settingsMu sync.Mutex

func settingsPath() (string, error) {
	root, err := BackupRoot() // %LOCALAPPDATA%\WM-Uploader\backup
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(root), "devices.json"), nil
}

type deviceSettings map[string]struct {
	Gen int `json:"gen"`
}

func loadSettings() deviceSettings {
	s := deviceSettings{}
	if p, err := settingsPath(); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &s)
		}
	}
	return s
}

// SavedGeneration returns the generation the user chose for this device (0 = none).
func (d *Device) SavedGeneration() int {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return loadSettings()[d.ID()].Gen
}

// SaveGeneration remembers the generation for this device; 0 forgets it.
func (d *Device) SaveGeneration(gen int) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	p, err := settingsPath()
	if err != nil {
		return err
	}
	s := loadSettings()
	if gen == 0 {
		delete(s, d.ID())
	} else {
		s[d.ID()] = struct {
			Gen int `json:"gen"`
		}{gen}
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
