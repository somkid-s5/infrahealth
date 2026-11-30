//go:build windows

package persistence

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockDatabaseFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlapped); err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrDatabaseInUse
		}
		return nil, err
	}
	// Never remove the lock file: unlinking it could let a new process lock a
	// different file while an existing process still owns this one.
	return file, nil
}
