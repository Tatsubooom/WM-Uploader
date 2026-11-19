package device

import "testing"

func TestParseIDs(t *testing.T) {
	u, ok := parseIDs(`USB\VID_054C&PID_02E3\5&1A2B3C&0&2`, `USBSTOR\DISK&VEN_SONY&PROD_WALKMAN&REV_1.00\0123&0`)
	if !ok || u.VID != 0x054C || u.PID != 0x02E3 || u.Vendor != "SONY" || u.Product != "WALKMAN" {
		t.Fatalf("parseIDs = %+v %v", u, ok)
	}
	if m, ok := LookupModel(u.VID, u.PID); !ok || m.Gen != 7 {
		t.Errorf("LookupModel = %+v %v", m, ok)
	}
	if _, ok := parseIDs(`PCI\VEN_8086&DEV_1234`, ""); ok {
		t.Error("PCI accepted")
	}
	if _, ok := LookupModel(0x1234, 0x02E3); ok {
		t.Error("non-Sony accepted")
	}
}
