//go:build !wails || !windows

package main

import (
	"context"
	"errors"
)

var errWailsUnavailable = errors.New(`Desktop UI is not included in this binary; use --json/--diagnostic or build on Windows with -tags "wails production"`)

func uiModeAvailable() bool {
	return false
}

func runDesktop(context.Context, string, string) error {
	return errWailsUnavailable
}

func showDesktopStartupError(error) {}
