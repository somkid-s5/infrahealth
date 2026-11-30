//go:build !windows

package activedirectory

import "os/exec"

func nativeExecutable(name string) (string, error) { return exec.LookPath(name) }
