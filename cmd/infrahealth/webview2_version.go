package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var errWebView2RuntimeMissing = errors.New("Microsoft Edge WebView2 Evergreen Runtime is not installed")

func validWebView2Version(value string) bool {
	parts := strings.Split(strings.TrimSpace(value), ".")
	if len(parts) != 4 {
		return false
	}
	var nonZero bool
	for _, part := range parts {
		versionPart, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return false
		}
		nonZero = nonZero || versionPart != 0
	}
	return nonZero
}

func webView2StartupMessage(err error) string {
	if errors.Is(err, errWebView2RuntimeMissing) {
		return "Microsoft Edge WebView2 Runtime is required to run Infra Health Desktop. Install the Evergreen Runtime from https://developer.microsoft.com/microsoft-edge/webview2/ or rerun the installer."
	}
	return "Infra Health Desktop could not start: " + strings.TrimSpace(fmt.Sprint(err))
}
