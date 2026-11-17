//go:build windows

package device

import (
	"golang.org/x/sys/windows"
)

func candidateRoots() []string {
	var out []string
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		switch windows.GetDriveType(p) {
		case windows.DRIVE_REMOVABLE, windows.DRIVE_FIXED:
			out = append(out, root)
		}
	}
	return out
}

func volumeInfo(root string) (string, uint32) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", 0
	}
	var name [windows.MAX_PATH + 1]uint16
	var serial, maxLen, flags uint32
	if err := windows.GetVolumeInformation(p, &name[0], uint32(len(name)), &serial, &maxLen, &flags, nil, 0); err != nil {
		return "", 0
	}
	return windows.UTF16ToString(name[:]), serial
}

// Space returns the free and total bytes of the volume.
func (d *Device) Space() (free, total uint64) {
	p, err := windows.UTF16PtrFromString(d.Root)
	if err != nil {
		return 0, 0
	}
	var avail, tot, totFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &tot, &totFree); err != nil {
		return 0, 0
	}
	return avail, tot
}
