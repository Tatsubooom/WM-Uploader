// Package device finds Walkmans (drives with an OMGAUDIO folder) and backs them up.
package device

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Device is a mounted Walkman.
type Device struct {
	Root   string // e.g. `D:\`
	Label  string
	Serial uint32 // volume serial number
}

// OMG returns the OMGAUDIO folder path.
func (d *Device) OMG() string { return filepath.Join(d.Root, "OMGAUDIO") }

// ID is a stable identifier used for per-device storage on the PC.
func (d *Device) ID() string { return fmt.Sprintf("%08X", d.Serial) }

func (d *Device) String() string {
	label := d.Label
	if label == "" {
		label = "(no label)"
	}
	return fmt.Sprintf("%s %s serial=%s", strings.TrimRight(d.Root, `\`), label, d.ID())
}

// Find lists drives that contain an OMGAUDIO folder.
func Find() ([]*Device, error) {
	var out []*Device
	for _, root := range candidateRoots() {
		st, err := os.Stat(filepath.Join(root, "OMGAUDIO"))
		if err != nil || !st.IsDir() {
			continue
		}
		d := &Device{Root: root}
		d.Label, d.Serial = volumeInfo(root)
		out = append(out, d)
	}
	return out, nil
}

// Open returns the device at root (e.g. "D:" or `D:\`), checking for OMGAUDIO.
func Open(root string) (*Device, error) {
	if len(root) == 2 && root[1] == ':' {
		root += `\`
	}
	if st, err := os.Stat(filepath.Join(root, "OMGAUDIO")); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s に OMGAUDIO フォルダがありません", root)
	}
	d := &Device{Root: root}
	d.Label, d.Serial = volumeInfo(root)
	return d, nil
}

// Auto returns the only connected Walkman, or an error if there are none or several.
func Auto() (*Device, error) {
	ds, err := Find()
	if err != nil {
		return nil, err
	}
	switch len(ds) {
	case 0:
		return nil, fmt.Errorf("Walkman（OMGAUDIO のあるドライブ）が見つかりません")
	case 1:
		return ds[0], nil
	default:
		return nil, fmt.Errorf("Walkman が複数あります。-d で指定してください")
	}
}
