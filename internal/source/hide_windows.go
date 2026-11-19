//go:build windows

package source

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps yt-dlp from opening a console window when started from the GUI.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
