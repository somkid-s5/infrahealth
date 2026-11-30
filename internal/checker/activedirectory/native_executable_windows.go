//go:build windows

package activedirectory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Credentialed native tools must come from Windows, never the working
// directory or a caller-controlled PATH entry next to an extracted ZIP.
func nativeExecutable(name string) (string, error) {
	directory, err := windows.GetSystemDirectory()
	if err != nil {
		return "", errors.New("Windows system directory is unavailable")
	}
	var path string
	switch strings.ToLower(name) {
	case "powershell.exe":
		path = filepath.Join(directory, "WindowsPowerShell", "v1.0", "powershell.exe")
	case "nltest.exe", "repadmin.exe":
		path = filepath.Join(directory, strings.ToLower(name))
	default:
		return "", errors.New("AD native executable is not allowlisted")
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", errors.New("Required Windows AD tool is unavailable")
	}
	return path, nil
}
