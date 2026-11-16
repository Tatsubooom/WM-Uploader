//go:build !windows

package device

func candidateRoots() []string                { return nil }
func volumeInfo(root string) (string, uint32) { return "", 0 }
