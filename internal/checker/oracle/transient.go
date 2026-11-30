package oracle

import (
	"context"
	"time"
)

func transientProbeError(err error) bool {
	if err == nil {
		return false
	}
	switch kindOf(err) {
	case ErrorTimeout, ErrorUnavailable:
		return true
	}
	return false
}

func waitForProbeRetry(ctx context.Context) bool {
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}
