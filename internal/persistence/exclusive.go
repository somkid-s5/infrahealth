package persistence

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// OpenExclusive reserves file-backed console state before migrations or crash
// recovery can run. The operating system releases the lock after a crash.
func OpenExclusive(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" || path == ":memory:" || strings.HasPrefix(strings.ToLower(path), "file:") {
		return nil, errors.New("exclusive local storage requires a filesystem path")
	}
	canonical, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(canonical)
	if err == nil {
		canonical = resolved
	} else if os.IsNotExist(err) {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(canonical))
		if parentErr != nil {
			return nil, parentErr
		}
		canonical = filepath.Join(parent, filepath.Base(canonical))
	} else {
		return nil, err
	}
	lock, err := lockDatabaseFile(canonical + ".lock")
	if err != nil {
		return nil, err
	}
	store, err := Open(ctx, canonical)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	store.instanceLock = lock
	return store, nil
}
