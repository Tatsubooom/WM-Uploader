//go:build windows

package device

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GUID_DEVINTERFACE_DISK
var guidDisk = windows.GUID{Data1: 0x53f56307, Data2: 0xb6bf, Data3: 0x11d0, Data4: [8]byte{0x94, 0xf2, 0x00, 0xa0, 0xc9, 0x1e, 0xfb, 0x8b}}

// DEVPKEY_Device_Parent
var devpkeyParent = windows.DEVPROPKEY{
	FmtID: windows.DEVPROPGUID{Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706, Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}},
	PID:   8,
}

const ioctlStorageGetDeviceNumber = 0x2D1080

type storageDeviceNumber struct {
	DeviceType, DeviceNumber, PartitionNumber uint32
}

// diskNumber returns the physical disk number of a volume ("\.\D:") or disk interface path.
func diskNumber(path string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var n storageDeviceNumber
	var ret uint32
	if err := windows.DeviceIoControl(h, ioctlStorageGetDeviceNumber, nil, 0,
		(*byte)(unsafe.Pointer(&n)), uint32(unsafe.Sizeof(n)), &ret, nil); err != nil {
		return 0, err
	}
	return n.DeviceNumber, nil
}

// USB finds the USB device the drive belongs to: volume -> disk number -> disk device -> its parent.
// It only reads device properties (no I/O to the player).
func (d *Device) USB() (USBInfo, error) {
	want, err := diskNumber(`\\.\` + strings.TrimSuffix(d.Root, `\`))
	if err != nil {
		return USBInfo{}, err
	}
	set, err := windows.SetupDiGetClassDevsEx(&guidDisk, "", 0, windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE, 0, "")
	if err != nil {
		return USBInfo{}, err
	}
	defer windows.SetupDiDestroyDeviceInfoList(set)
	for i := 0; ; i++ {
		info, err := windows.SetupDiEnumDeviceInfo(set, i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			break
		}
		if err != nil {
			continue
		}
		diskID, err := windows.SetupDiGetDeviceInstanceId(set, info)
		if err != nil {
			continue
		}
		ifs, err := windows.CM_Get_Device_Interface_List(diskID, &guidDisk, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
		if err != nil {
			continue
		}
		match := false
		for _, f := range ifs {
			if n, err := diskNumber(f); err == nil && n == want {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		v, err := windows.SetupDiGetDeviceProperty(set, info, &devpkeyParent)
		if err != nil {
			return USBInfo{}, err
		}
		parent, _ := v.(string)
		if u, ok := parseIDs(parent, diskID); ok {
			return u, nil
		}
		return USBInfo{InstanceID: parent}, errors.New("USB 接続のドライブではありません")
	}
	return USBInfo{}, errors.New("ドライブに対応するディスクが見つかりません")
}
