package core

import (
	"errors"
	"fmt"

	"github.com/Tatsubooom/WM-Uploader/internal/device"
	"github.com/Tatsubooom/WM-Uploader/internal/omg"
)

// Profile is what a player generation can do. Generations follow JSymphonic's numbering:
// 4 = NW-A1000/A3000/A60x, 5 = NW-E00x, 6 = NW-S20x, 7 = NW-S70x/E01x/A80x etc.
// Generation 3 and older need a per-device key (MP3 is encrypted) and are not supported.
type Profile struct {
	Gen    int        `json:"gen"`
	Layout omg.Layout `json:"-"`
	// Covers: the player shows cover art (OMA GEOB + 20P thumbnails, extended layout only).
	Covers bool `json:"covers"`
	// AAC: AAC can be transferred. Only verified on generation 7; older players get MP3 only.
	AAC bool `json:"aac"`
	// ArtistMaxCols is the width limit of artist names (0 = only the DB's 61 code units).
	ArtistMaxCols int `json:"artistMaxCols"`
}

// MinGen / MaxGen are the supported generations.
const (
	MinGen = 4
	MaxGen = 7
)

// GenExamples names typical models of each generation (for choosing in the UI).
var GenExamples = map[int]string{
	4: "NW-A1000 / A1200 / A3000 / A60x",
	5: "NW-E002 / E003 / E005",
	6: "NW-S202 / S203 / S205",
	7: "NW-S70x / S60x / S71x / S61x / E01x / A80x / A91x",
}

// ErrUnknownGeneration means the player could not be identified; the user has to choose.
var ErrUnknownGeneration = errors.New("Walkman の世代がわかりません。機種に合った世代を選んでください（GUI の機種欄、または wmcli gen）")

// ProfileFor returns the profile of a generation.
func ProfileFor(gen int) (Profile, error) {
	switch {
	case gen == 0:
		return Profile{}, ErrUnknownGeneration
	case gen >= 1 && gen <= 3:
		return Profile{}, fmt.Errorf("第%d世代の機種は、転送に機器ごとの暗号鍵（DvID.DAT）と MP3 の暗号化が必要なため対応していません", gen)
	case gen == 7:
		return Profile{Gen: 7, Layout: omg.LayoutExtended, Covers: true, AAC: true, ArtistMaxCols: ArtistMaxCols}, nil
	case gen >= MinGen && gen < 7:
		return Profile{Gen: gen, Layout: omg.LayoutBasic}, nil
	}
	return Profile{}, fmt.Errorf("第%d世代には対応していません", gen)
}

// Identity is how a connected player was recognised.
type Identity struct {
	Gen   int    `json:"gen"`
	Model string `json:"model"` // e.g. "NW-S70xF"; "" if unknown
	// Source: "user" (chosen and saved), "usb" (product ID), "key" (DvID.DAT found),
	// "db" (SonicStage's extended database found) or "" (unknown).
	Source string `json:"source"`
	VID    uint16 `json:"vid"`
	PID    uint16 `json:"pid"`
	USB    string `json:"usb"` // INQUIRY vendor/product, e.g. "SONY WALKMAN"
}

// Identify recognises the player: the user's saved choice, then the USB product ID, then the
// key file (generation 3), then the database layout (generation 7).
func Identify(d *device.Device) Identity {
	id := Identity{}
	if u, err := d.USB(); err == nil {
		id.VID, id.PID = u.VID, u.PID
		id.USB = joinNonEmpty(u.Vendor, u.Product)
		if m, ok := device.LookupModel(u.VID, u.PID); ok {
			id.Model = m.Name
			if m.Gen != 0 {
				id.Gen, id.Source = m.Gen, "usb"
				if m.KeyGen != 0 && d.HasKeyFile() {
					id.Gen = m.KeyGen
				}
			}
		}
	}
	if g := d.SavedGeneration(); g != 0 {
		id.Gen, id.Source = g, "user"
		return id
	}
	if id.Gen != 0 {
		return id
	}
	if d.HasKeyFile() {
		id.Gen, id.Source = 3, "key"
	} else if omg.IsExtendedDir(d.OMG()) {
		id.Gen, id.Source = 7, "db"
	}
	return id
}

func joinNonEmpty(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + " " + b
}
