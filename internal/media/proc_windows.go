//go:build windows

package media

import (
	"os/exec"
	"syscall"
)

// hide starts the process without a console. From the GUI (a windows-subsystem program) every
// console program would otherwise get a console window of its own, and keys typed while one has
// the focus reach ffmpeg ("q" stops the conversion halfway).
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
