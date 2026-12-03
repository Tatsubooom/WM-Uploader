//go:build windows

package source

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// hideWindow keeps yt-dlp from opening a console window when started from the GUI, and makes
// cancelling stop the whole process tree. yt-dlp.exe (PyInstaller) runs the real program in a child
// process, which also starts ffmpeg: killing only the started process left the download running
// to the end, holding its output pipe and files.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	cmd.Cancel = func() error {
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		kill.Run()
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 5 * time.Second
}
