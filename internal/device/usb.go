package device

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// USBInfo identifies the USB device behind a drive.
type USBInfo struct {
	VID, PID uint16
	// Vendor / Product are the SCSI INQUIRY strings Windows puts in the disk's instance ID
	// (e.g. "SONY" / "WALKMAN"); they rarely name the model.
	Vendor, Product string
	InstanceID      string // the USB device's instance ID (USB\VID_054C&PID_02E3\...)
}

// SonyVID is Sony's USB vendor ID.
const SonyVID = 0x054C

func (u USBInfo) String() string {
	return fmt.Sprintf("%04X:%04X %s %s", u.VID, u.PID, u.Vendor, u.Product)
}

var vidPidRe = regexp.MustCompile(`(?i)VID_([0-9A-F]{4})&PID_([0-9A-F]{4})`)
var venProdRe = regexp.MustCompile(`(?i)VEN_([^&\\]*)&PROD_([^&\\]*)`)

// parseIDs fills VID/PID from a USB instance ID and vendor/product from a USBSTOR disk instance ID.
func parseIDs(usbID, diskID string) (USBInfo, bool) {
	u := USBInfo{InstanceID: usbID}
	m := vidPidRe.FindStringSubmatch(usbID)
	if m == nil {
		return u, false
	}
	v, _ := strconv.ParseUint(m[1], 16, 16)
	p, _ := strconv.ParseUint(m[2], 16, 16)
	u.VID, u.PID = uint16(v), uint16(p)
	if m := venProdRe.FindStringSubmatch(diskID); m != nil {
		clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "_", " ")) }
		u.Vendor, u.Product = clean(m[1]), clean(m[2])
	}
	return u, true
}
