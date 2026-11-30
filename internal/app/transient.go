package app

import (
	"context"
	"errors"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/runner"
	"strings"
	"time"
)

// Retry only a timed-out worker, once, using a new process and deadline.
// Failed authentication, host keys, configuration, and malformed output are
// not transient. Only the final attempt is persisted by StartRun.
func (s *Service) runWorkerWithRetry(ctx context.Context, request domain.WorkerRequest, budget time.Duration, sink func(domain.ProgressEvent)) (domain.Result, error) {
	started := s.now()
	for attempt := 0; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, budget)
		result, err := s.workers.Run(attemptCtx, request, func(event domain.ProgressEvent) {
			// The service emits terminal progress after selecting the final result.
			if strings.EqualFold(event.Phase, "completed") {
				return
			}
			if sink != nil {
				sink(event)
			}
		})
		cancel()
		var workerErr *runner.WorkerError
		timedOut := errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &workerErr) && workerErr.Kind == runner.FailureTimeout)
		if attempt > 0 || !timedOut || ctx.Err() != nil {
			if attempt > 0 {
				result.StartedAt = started
				result.DurationMillis = s.now().Sub(started).Milliseconds()
				result.Evidence = append(result.Evidence, domain.Evidence{Label: "execution:retry", Value: "Retried once after a worker timeout"})
			}
			return result, err
		}
		if sink != nil {
			sink(domain.ProgressEvent{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, CheckerKey: request.Run.Target.CheckerKey, Phase: "COLLECTING", Message: "การตรวจหมดเวลา กำลังเชื่อมต่อใหม่และลองอีกครั้ง (2/2)", At: s.now()})
		}
		timer := time.NewTimer(350 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return result, ctx.Err()
		case <-timer.C:
		}
	}
}
