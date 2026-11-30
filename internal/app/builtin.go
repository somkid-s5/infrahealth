package app

import (
	"context"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/runner"
)

// DeterministicChecker is intentionally small and network-free. It keeps the
// application-service seam executable in CI without adding demo data to a
// fresh installation.
type DeterministicChecker struct{}

func (DeterministicChecker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerDeterministic, DisplayName: "Deterministic built-in", Version: "1.0.0"}
}

func (DeterministicChecker) Validate(target domain.Target) []domain.ValidationError {
	return domain.ValidateTarget(target)
}

func (DeterministicChecker) TestConnection(_ context.Context, target domain.Target) domain.ConnectionResult {
	return domain.ConnectionResult{Status: domain.StatusOK, Summary: "Deterministic checker is available", CollectionMethod: "built-in deterministic checker", CheckedAt: time.Now().UTC()}
}

func (DeterministicChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	return runner.RunDeterministic(ctx, request, sink)
}
