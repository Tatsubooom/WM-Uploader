//go:build live

package device

import (
	"os"
	"testing"
)

// go test -tags live -run TestUSBLive ./internal/device  (WMU_DRIVE=E: to pick a drive)
func TestUSBLive(t *testing.T) {
	roots := candidateRoots()
	if v := os.Getenv("WMU_DRIVE"); v != "" {
		roots = []string{v + `\`}
	}
	for _, r := range roots {
		u, err := (&Device{Root: r}).USB()
		t.Logf("%s: %+v err=%v", r, u, err)
	}
}
