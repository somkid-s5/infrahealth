//go:build !windows

package processutil

import "os/exec"

// HideConsole is a no-op on platforms without Windows console windows.
func HideConsole(_ *exec.Cmd) {}
