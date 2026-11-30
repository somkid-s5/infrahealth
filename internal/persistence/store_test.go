package persistence

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

func TestServiceCheckerMigrationPreservesTargetsAndHistory(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target := testTarget()
	target.CheckerKey = domain.CheckerServiceChecks
	if err := store.SaveTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{ID: "upgrade-run", Scope: domain.ScopeTarget, StartedAt: target.CreatedAt}
	if err := store.CreateRun(ctx, run, []domain.Target{target}); err != nil {
		t.Fatal(err)
	}
	result := domain.Result{RunID: run.ID, TargetID: target.ID, CheckerKey: target.CheckerKey, Status: domain.StatusOK, StartedAt: run.StartedAt, CompletedAt: run.StartedAt.Add(time.Second)}
	if err := store.FinalizeRun(ctx, run.ID, domain.RunCompleted, []domain.Result{result}, result.CompletedAt); err != nil {
		t.Fatal(err)
	}
	legacy := string([]byte{116, 114, 100, 45, 97, 112, 105})
	if _, err := store.DB().ExecContext(ctx, `UPDATE targets SET checker_key=?; UPDATE run_targets SET target_json=json_set(target_json,'$.checkerKey',?), result_json=json_set(result_json,'$.checkerKey',?); DELETE FROM schema_migrations WHERE version=5`, legacy, legacy, legacy); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	targets, err := store.ListTargets(ctx)
	if err != nil || len(targets) != 1 || targets[0].CheckerKey != domain.CheckerServiceChecks {
		t.Fatalf("target migration: %+v, %v", targets, err)
	}
	snapshot, err := store.GetRun(ctx, run.ID)
	if err != nil || len(snapshot.Targets) != 1 || len(snapshot.Results) != 1 || snapshot.Targets[0].CheckerKey != domain.CheckerServiceChecks || snapshot.Results[0].CheckerKey != domain.CheckerServiceChecks {
		t.Fatalf("history migration: %+v, %v", snapshot, err)
	}
	summary, err := store.GetRunSummary(ctx, run.ID)
	if err != nil || len(summary.Results) != 1 || summary.Results[0].CheckerKey != domain.CheckerServiceChecks {
		t.Fatalf("summary migration: %+v, %v", summary, err)
	}
}

func TestReportSummariesBackfillAndKeepDetailOnDemand(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target := testTarget()
	target.Transport.AllowInsecureHTTP = true
	target.Transport.AllowInsecureTLS = true
	target.Configuration["transportWarning"] = "Legacy pinned transport"
	run := domain.Run{ID: "legacy-run", Scope: domain.ScopeTarget, StartedAt: target.CreatedAt}
	if err := store.CreateRun(ctx, run, []domain.Target{target}); err != nil {
		t.Fatal(err)
	}
	result := domain.Result{
		RunID: run.ID, TargetID: target.ID, CheckerKey: target.CheckerKey, Status: domain.StatusWarning,
		Summary: "Needs review", StartedAt: run.StartedAt, CompletedAt: run.StartedAt.Add(time.Second),
		DurationMillis: 1000, Partial: true,
		Findings:     []domain.Finding{{Title: "First", Detail: "Expected warning"}, {Title: "Second"}},
		Measurements: []domain.Measurement{{Name: "fixture-detail", Value: 12}},
		Evidence:     []domain.Evidence{{Label: "fixture-detail", Value: "full evidence"}},
	}
	if err := store.FinalizeRun(ctx, run.ID, domain.RunCompleted, []domain.Result{result}, result.CompletedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(ctx, `
		DROP TRIGGER run_result_summaries_insert;
		DROP TRIGGER run_result_summaries_update;
		DROP VIEW run_result_summary_source;
		DROP TABLE run_result_summaries;
		DELETE FROM schema_migrations WHERE version = 4
	`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.GetRunSummary(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Results) != 1 || len(snapshot.Targets) != 1 {
		t.Fatalf("expected one result and one target, got %d results and %d targets", len(snapshot.Results), len(snapshot.Targets))
	}
	got := snapshot.Results[0]
	if got.Summary != result.Summary || !got.Partial || got.DurationMillis != result.DurationMillis ||
		len(got.Findings) != 1 || got.Findings[0].Detail != "Expected warning" ||
		len(got.Measurements) != 0 || len(got.Evidence) != 0 {
		t.Fatalf("unexpected summary: %+v", got)
	}
	if summarized := snapshot.Targets[0]; !summarized.Transport.AllowInsecureHTTP ||
		!summarized.Transport.AllowInsecureTLS || summarized.Configuration["transportWarning"] != "Legacy pinned transport" {
		t.Fatalf("unexpected target summary: %+v", summarized)
	}
	details, err := store.ListResultDetails(ctx, []domain.ResultRef{
		{RunID: "missing", TargetID: target.ID}, {RunID: run.ID, TargetID: target.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	full, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details, full.Results) {
		t.Fatalf("requested details differ from the full snapshot: %+v", details)
	}
	if err := store.ApplyRetention(ctx, run.StartedAt.AddDate(1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	var summaries int
	if err := store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM run_result_summaries").Scan(&summaries); err != nil || summaries != 0 {
		t.Fatalf("summary retention left %d records, error %v", summaries, err)
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "infra-health.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func testTarget() domain.Target {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	return domain.Target{ID: "target-1", Name: "Deterministic target", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Configuration: map[string]string{"mode": "test"}, Enabled: true, Transport: domain.DefaultTransportPolicy(), CreatedAt: now, UpdatedAt: now}
}

func TestStorePersistsSafeTargetAndImmutableRunSnapshot(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	target := testTarget()
	target.Configuration["password"] = "must-not-enter-SQLite"
	if err := store.SaveTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetTarget(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Configuration["password"] == "must-not-enter-SQLite" {
		t.Fatal("secret value was persisted in Target configuration")
	}

	run := domain.Run{ID: "run-1", Scope: domain.ScopeTarget, State: domain.RunQueued, StartedAt: target.CreatedAt, OverallStatus: domain.StatusUnknown, TargetIDs: []string{target.ID}}
	if err := store.CreateRun(ctx, run, []domain.Target{loaded}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkRunRunning(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	result := domain.Result{RunID: run.ID, TargetID: target.ID, CheckerKey: target.CheckerKey, Status: domain.StatusWarning, StartedAt: target.CreatedAt, CompletedAt: target.CreatedAt.Add(time.Second), Summary: "one finding", Findings: []domain.Finding{{Code: "test", Title: "Test finding", Detail: "safe detail", Severity: domain.StatusWarning}}, Measurements: []domain.Measurement{{Name: "sample", Value: 1, Unit: "count"}}}
	if err := store.FinalizeRun(ctx, run.ID, domain.RunCompleted, []domain.Result{result}, result.CompletedAt); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Run.State != domain.RunCompleted || snapshot.Run.OverallStatus != domain.StatusWarning || len(snapshot.Results) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	if err := store.FinalizeRun(ctx, run.ID, domain.RunCompleted, []domain.Result{result}, result.CompletedAt); !errors.Is(err, ErrImmutable) {
		t.Fatalf("second finalization error = %v, want ErrImmutable", err)
	}
}

func TestStorePersistsSSHFingerprintInDedicatedTrustTable(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	target := testTarget()
	target.Transport.SSHFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" // SaveTarget must not accept this as a pin.
	target.Transport.AcceptUnknownSSHHostKeys = true
	if err := store.SaveTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetTarget(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Transport.SSHFingerprint != "" {
		t.Fatalf("editable Target save persisted an unconfirmed pin: %q", loaded.Transport.SSHFingerprint)
	}
	if !loaded.Transport.AcceptUnknownSSHHostKeys {
		t.Fatal("Target save lost the explicit legacy SSH compatibility policy")
	}
	if err := store.SaveTargetSSHFingerprint(ctx, target.ID, "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.GetTarget(ctx, target.ID)
	if err != nil || loaded.Transport.SSHFingerprint != "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("loaded confirmed pin = %q, %v", loaded.Transport.SSHFingerprint, err)
	}
	if err := store.SaveTargetSSHFingerprint(ctx, target.ID, "SHA256:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="); !errors.Is(err, ErrTargetFingerprintPinned) {
		t.Fatalf("changed fingerprint error = %v, want ErrTargetFingerprintPinned", err)
	}
	updated := loaded
	updated.Name = "renamed"
	updated.UpdatedAt = updated.UpdatedAt.Add(time.Minute)
	if err := store.SaveTarget(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if loaded, err = store.GetTarget(ctx, target.ID); err != nil || loaded.Transport.SSHFingerprint == "" {
		t.Fatalf("ordinary Target edit lost pin: %q, %v", loaded.Transport.SSHFingerprint, err)
	}
	updated.Configuration = map[string]string{"mode": "changed"}
	updated.UpdatedAt = updated.UpdatedAt.Add(time.Minute)
	if err := store.SaveTarget(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if loaded, err = store.GetTarget(ctx, target.ID); err != nil || loaded.Transport.SSHFingerprint != "" {
		t.Fatalf("Target identity edit retained stale pin: %q, %v", loaded.Transport.SSHFingerprint, err)
	}
}

func TestStoreRecoversActiveRunAsInterruptedUnknown(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	target := testTarget()
	if err := store.SaveTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{ID: "run-recovery", Scope: domain.ScopeTarget, State: domain.RunQueued, StartedAt: target.CreatedAt, OverallStatus: domain.StatusUnknown, TargetIDs: []string{target.ID}}
	if err := store.CreateRun(ctx, run, []domain.Target{target}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkRunRunning(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RecoverActiveRuns(ctx, target.CreatedAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Run.State != domain.RunInterrupted || len(snapshot.Results) != 1 || snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("unexpected recovery snapshot: %#v", snapshot)
	}
	if !strings.Contains(snapshot.Results[0].Summary, "Interrupted") {
		t.Fatalf("recovery summary = %q", snapshot.Results[0].Summary)
	}
}

func TestStorePersistsActivityAcrossStoreReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "infra-health.db")
	store, err := Open(ctx, databasePath)
	if err != nil {
		t.Fatal(err)
	}
	event := report.ActivityEvent{ID: "activity-1", Kind: "run.started", Title: "Morning Run started", Detail: "password=must-not-persist", RunID: "run-1", At: time.Date(2026, 9, 17, 1, 2, 3, 0, time.UTC)}
	if err := store.AppendActivity(ctx, event); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(ctx, databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	events, err := reopened.ListActivity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ID != event.ID {
		t.Fatalf("reopened activity = %#v", events)
	}
	if strings.Contains(events[0].Detail, "must-not-persist") {
		t.Fatalf("activity detail leaked a secret-shaped value: %#v", events[0])
	}
}
