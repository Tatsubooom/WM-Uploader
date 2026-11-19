//go:build !windows

package source

import "os/exec"

func hideWindow(*exec.Cmd) {}
