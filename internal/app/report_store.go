package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

var errReportSnapshotWritesUnavailable = errors.New("report snapshot writes are owned by application run persistence")

// runLister is intentionally optional on StateStore. The original application
// seam only needed the current run, while History and Active Issues need a
// bounded read of completed runs. SQLite implements this capability without
// forcing deterministic test stores or alternate hosts to change immediately.
type runLister interface {
	ListRuns(context.Context, int) ([]domain.Run, error)
}

type reportActivityStore interface {
	AppendActivity(context.Context, report.ActivityEvent) error
	ListActivity(context.Context) ([]report.ActivityEvent, error)
}

// reportStoreAdapter connects the report mapping service to the application's
// persistence seam. Run snapshots are read from the immutable SQLite run
// records, and checker payloads are reconstructed from the display-safe
// measurements/evidence already stored with each result. SQLite-backed
// activity is durable; deterministic StateStore implementations retain the
// in-process fallback for compatibility.
type reportStoreAdapter struct {
	state StateStore

	mu         sync.RWMutex
	activities []report.ActivityEvent
}

func newReportStoreAdapter(state StateStore) *reportStoreAdapter {
	return &reportStoreAdapter{state: state}
}

func (a *reportStoreAdapter) reportBackend() (report.Store, bool) {
	backend, ok := a.state.(report.Store)
	return backend, ok
}

func (a *reportStoreAdapter) GetSnapshot(ctx context.Context, runID string) (report.StoredSnapshot, error) {
	if backend, ok := a.reportBackend(); ok {
		return backend.GetSnapshot(ctx, runID)
	}
	snapshot, err := a.state.GetRun(ctx, runID)
	if err != nil {
		return report.StoredSnapshot{}, err
	}
	return report.StoredSnapshot{Snapshot: snapshot, CheckerPayloads: checkerPayloads(snapshot)}, nil
}

func (a *reportStoreAdapter) ListSnapshots(ctx context.Context) ([]report.StoredSnapshot, error) {
	if backend, ok := a.reportBackend(); ok {
		return backend.ListSnapshots(ctx)
	}
	if backend, ok := a.state.(interface {
		ListReportSnapshots(context.Context, int) ([]report.StoredSnapshot, error)
	}); ok {
		return backend.ListReportSnapshots(ctx, report.RetentionRunLimit)
	}
	lister, ok := a.state.(runLister)
	if !ok {
		return nil, errors.New("application StateStore does not expose run listing")
	}
	runs, err := lister.ListRuns(ctx, report.RetentionRunLimit)
	if err != nil {
		return nil, fmt.Errorf("list runs for report: %w", err)
	}
	snapshots := make([]report.StoredSnapshot, 0, len(runs))
	for _, run := range runs {
		snapshot, err := a.state.GetRun(ctx, run.ID)
		if err != nil {
			return nil, fmt.Errorf("load run %q for report: %w", run.ID, err)
		}
		snapshots = append(snapshots, report.StoredSnapshot{Snapshot: snapshot, CheckerPayloads: checkerPayloads(snapshot)})
	}
	return snapshots, nil
}

func checkerPayloads(snapshot domain.RunSnapshot) map[string]any {
	if len(snapshot.Results) == 0 {
		return nil
	}
	payloads := make(map[string]any, len(snapshot.Results))
	for _, result := range snapshot.Results {
		payloads[result.TargetID] = map[string]any{
			"checkerKey":       result.CheckerKey,
			"measurements":     result.Measurements,
			"evidence":         result.Evidence,
			"collectionMethod": result.CollectionMethod,
		}
	}
	return payloads
}

func (a *reportStoreAdapter) SaveSnapshot(ctx context.Context, stored report.StoredSnapshot) error {
	if backend, ok := a.reportBackend(); ok {
		return backend.SaveSnapshot(ctx, stored)
	}
	return errReportSnapshotWritesUnavailable
}

func (a *reportStoreAdapter) ReplaceSnapshot(ctx context.Context, stored report.StoredSnapshot) error {
	if backend, ok := a.reportBackend(); ok {
		return backend.ReplaceSnapshot(ctx, stored)
	}
	return errReportSnapshotWritesUnavailable
}

func (a *reportStoreAdapter) DeleteSnapshot(ctx context.Context, runID string) error {
	if backend, ok := a.reportBackend(); ok {
		return backend.DeleteSnapshot(ctx, runID)
	}
	return errReportSnapshotWritesUnavailable
}

func (a *reportStoreAdapter) AppendActivity(ctx context.Context, event report.ActivityEvent) error {
	if backend, ok := a.state.(reportActivityStore); ok {
		return backend.AppendActivity(ctx, event)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.activities = append(a.activities, event)
	return nil
}

func (a *reportStoreAdapter) ListActivity(ctx context.Context) ([]report.ActivityEvent, error) {
	if backend, ok := a.state.(reportActivityStore); ok {
		return backend.ListActivity(ctx)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]report.ActivityEvent(nil), a.activities...), nil
}
