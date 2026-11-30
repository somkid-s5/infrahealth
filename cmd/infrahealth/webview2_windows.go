//go:build wails && windows && !mock

package main

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

func requireWebView2Runtime() error {
	locations := []struct {
		hive registry.Key
		path string
	}{
		{hive: registry.LOCAL_MACHINE, path: `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{hive: registry.LOCAL_MACHINE, path: `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{hive: registry.CURRENT_USER, path: `Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
	}
	var accessErrors []error
	for _, location := range locations {
		key, err := registry.OpenKey(location.hive, location.path, registry.QUERY_VALUE)
		if err != nil {
			if !errors.Is(err, registry.ErrNotExist) {
				accessErrors = append(accessErrors, err)
			}
			continue
		}
		version, _, readErr := key.GetStringValue("pv")
		closeErr := key.Close()
		if readErr != nil && !errors.Is(readErr, registry.ErrNotExist) {
			accessErrors = append(accessErrors, readErr)
		}
		if closeErr != nil {
			accessErrors = append(accessErrors, closeErr)
		}
		if validWebView2Version(version) {
			return nil
		}
	}
	if len(accessErrors) > 0 {
		return fmt.Errorf("inspect WebView2 runtime registration: %w", errors.Join(accessErrors...))
	}
	return errWebView2RuntimeMissing
}
