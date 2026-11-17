//go:build !windows

package device

func candidateRoots() []string                { return nil }
func volumeInfo(root string) (string, uint32) { return "", 0 }

// Space is not implemented outside Windows.
func (d *Device) Space() (free, total uint64) { return 0, 0 }
