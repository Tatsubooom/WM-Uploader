package cd

import "testing"

// Nirvana "Nevermind", values from the MusicBrainz API.
func TestDiscID(t *testing.T) {
	offs := []int{150, 22767, 41887, 58317, 72102, 91375, 104652, 115380, 132165, 143932, 159870, 174597}
	if got := DiscID(1, 12, 267257, offs); got != "I5l9cCSFccLKFEKS.7wqSZAorPU-" {
		t.Fatalf("DiscID = %s", got)
	}
}

func TestTOC(t *testing.T) {
	if got := TOC(1, 2, 3000, []int{150, 1500}); got != "1 2 3000 150 1500" {
		t.Fatalf("TOC = %q", got)
	}
}
