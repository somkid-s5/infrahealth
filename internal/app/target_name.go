package app

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"
)

func targetEndpointName(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if strings.Contains(endpoint, "://") {
		if parsed, err := url.Parse(endpoint); err == nil {
			return parsed.Hostname()
		}
		return ""
	}
	if host, _, err := net.SplitHostPort(endpoint); err == nil {
		return host
	}
	return strings.Trim(endpoint, "[]")
}

// DNS naming is best effort. An absent or slow PTR record must not block saving.
func resolveTargetName(ctx context.Context, endpoint string, lookup func(context.Context, string) ([]string, error)) string {
	host := targetEndpointName(endpoint)
	if net.ParseIP(host) == nil {
		return host
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	names, err := lookup(lookupCtx, host)
	if err == nil {
		for _, name := range names {
			name = strings.TrimSuffix(strings.TrimSpace(name), ".")
			if name != "" && !strings.ContainsAny(name, " \t\r\n/\\@") {
				return name
			}
		}
	}
	return host
}
