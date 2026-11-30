//go:build windows

package processutil

import (
	"os/exec"
	"syscall"
)

// HideConsole prevents command-line helpers launched by the desktop app from
// creating their own visible console windows.
func HideConsole(command *exec.Cmd) {
	if command == nil {
		return
	}
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
