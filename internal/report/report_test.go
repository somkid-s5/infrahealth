package report

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/security"
)

func reportTarget(id string, key domain.CheckerKey) domain.Target {
	return domain.Target{ID: id, Name: id + " name", CheckerKey: key, Endpoint: "192.0.2.1", Enabled: true}
}

func reportSnapshot(runID string, state domain.RunState, status domain.HealthStatus, started, completed time.Time, target domain.Target) StoredSnapshot {
	return StoredSnapshot{Snapshot: domain.RunSnapshot{
		Run:     domain.Run{ID: runID, Scope: domain.ScopeAll, State: state, StartedAt: started, CompletedAt: completed, OverallStatus: status, TargetIDs: []string{target.ID}},
		Targets: []domain.Target{target},
		Results: []domain.Result{{SchemaVersion: 1, CheckerVersion: "test/1", RunID: runID, TargetID: target.ID, CheckerKey: target.CheckerKey, Status: status, StartedAt: started, CompletedAt: completed, DurationMillis: completed.Sub(started).Milliseconds(), Summary: string(status) + " summary"}},
	}}
}

func TestHistoryIssuesAndImmutableSnapshots(t *testing.T) {
	store := NewMemoryStore()
	service := NewService(store)
	first := time.Date(2026, 9, 16, 1, 0, 0, 0, time.UTC)
	target := reportTarget("target-1", domain.CheckerMemory)
	if err := service.SaveSnapshot(context.Background(), reportSnapshot("run-warning", domain.RunCompleted, domain.StatusWarning, first, first.Add(time.Minute), target)); err != nil {
		t.Fatalf("SaveSnapshot() error = %v", err)
	}
	changed := reportSnapshot("run-warning", domain.RunCompleted, domain.StatusOK, first, first.Add(time.Minute), target)
	if err := service.SaveSnapshot(context.Background(), changed); !errors.Is(err, ErrSnapshotImmutable) {
		t.Fatalf("changed completed snapshot error = %v, want ErrSnapshotImmutable", err)
	}
	issues, err := service.ActiveIssues(context.Background())
	if err != nil || len(issues) != 1 || issues[0].Status != domain.StatusWarning {
		t.Fatalf("ActiveIssues() = %#v, %v; want one WARNING", issues, err)
	}
	later := reportSnapshot("run-ok", domain.RunCompleted, domain.StatusOK, first.Add(2*time.Hour), first.Add(2*time.Hour+time.Minute), target)
	if err := service.SaveSnapshot(context.Background(), later); err != nil {
		t.Fatalf("SaveSnapshot(later) error = %v", err)
	}
	issues, err = service.ActiveIssues(context.Background())
	if err != nil || len(issues) != 0 {
		t.Fatalf("later OK did not replace issue: %#v, %v", issues, err)
	}
	history, err := service.History(context.Background(), HistoryFilter{Scope: domain.ScopeChecker, CheckerKey: domain.CheckerMemory})
	if err != nil || len(history) != 2 || history[0].OverallStatus != domain.StatusOK {
		t.Fatalf("History() = %#v, %v; want latest OK then warning", history, err)
	}
}
func TestRecoveryFinalizesOnlyUnfinishedResultsAsUnknown(t *testing.T) {
	store := NewMemoryStore()
	service := NewService(store)
	started := time.Date(2026, 9, 16, 1, 0, 0, 0, time.UTC)
	target := reportTarget("target-1", domain.CheckerMemory)
	active := reportSnapshot("run-active", domain.RunRunning, domain.StatusOK, started, time.Time{}, target)
	active.Snapshot.Results = nil
	if err := service.SaveSnapshot(context.Background(), active); err != nil {
		t.Fatalf("SaveSnapshot(active) error = %v", err)
	}
	recovered, err := service.RecoverInterrupted(context.Background(), started.Add(time.Minute))
	if err != nil || len(recovered) != 1 {
		t.Fatalf("RecoverInterrupted() = %#v, %v", recovered, err)
	}
	if recovered[0].Snapshot.Run.State != domain.RunInterrupted || recovered[0].Snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("recovered snapshot = %#v", recovered[0].Snapshot)
	}
}

func TestRetentionKeepsRecentBoundedHistory(t *testing.T) {
	store := NewMemoryStore()
	service := NewService(store)
	now := time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC)
	target := reportTarget("target-1", domain.CheckerMemory)
	old := reportSnapshot("old", domain.RunCompleted, domain.StatusOK, now.Add(-RetentionAge-time.Minute), now.Add(-RetentionAge), target)
	if err := service.SaveSnapshot(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	newer := reportSnapshot("new", domain.RunCompleted, domain.StatusOK, now.Add(-time.Hour), now.Add(-time.Minute), target)
	if err := service.SaveSnapshot(context.Background(), newer); err != nil {
		t.Fatal(err)
	}
	removed, err := service.ApplyRetention(context.Background(), now)
	if err != nil || len(removed) != 1 || removed[0] != "old" {
		t.Fatalf("ApplyRetention() = %#v, %v; want old", removed, err)
	}
}

func TestExportIsVersionedSelfContainedAndRedacted(t *testing.T) {
	marker := "report-secret-marker-21"
	store := NewMemoryStore()
	clock := time.Date(2026, 9, 16, 3, 0, 0, 0, time.UTC)
	service := NewService(store, WithClock(func() time.Time { return clock }), WithRedactor(security.NewRedactor(marker)))
	target := reportTarget("target-1", domain.CheckerMemory)
	target.Transport.AllowInsecureHTTP = true
	stored := reportSnapshot("run-export", domain.RunCompleted, domain.StatusWarning, clock.Add(-time.Minute), clock, target)
	stored.Snapshot.Targets[0].Configuration = map[string]string{"password": marker, "transportWarning": "approved lab-only HTTP exception"}
	stored.Snapshot.Results[0].Summary = "<script>alert(1)</script>"
	stored.CheckerPayloads = map[string]any{"target-1": map[string]any{"token": marker, "safe": "value"}}
	if err := service.SaveSnapshot(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	jsonReport, err := service.ExportJSON(context.Background(), "run-export")
	if err != nil {
		t.Fatalf("ExportJSON() error = %v", err)
	}
	if strings.Contains(string(jsonReport), marker) || !strings.Contains(string(jsonReport), `"schemaVersion": 1`) || !strings.Contains(string(jsonReport), "server.memory") || !strings.Contains(string(jsonReport), "approved lab-only HTTP exception") {
		t.Fatalf("unsafe or incomplete JSON export: %s", jsonReport)
	}
	htmlReport, err := service.ExportHTML(context.Background(), "run-export")
	if err != nil || strings.Contains(string(htmlReport), marker) || !strings.Contains(string(htmlReport), "<!doctype html>") {
		t.Fatalf("unsafe or incomplete HTML export: %v %s", err, htmlReport)
	}
	if strings.Contains(string(htmlReport), "<script>alert(1)</script>") || !strings.Contains(string(htmlReport), "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("canonical HTML export did not escape result text: %s", htmlReport)
	}
	if !strings.Contains(string(htmlReport), "Insecure HTTP enabled") || !strings.Contains(string(htmlReport), "approved lab-only HTTP exception") {
		t.Fatalf("canonical report omitted the persistent transport warning: %s", htmlReport)
	}
}

func TestMixedCheckerFixtureMapsEveryCheckerIntoOneReport(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "testdata", "integration", "mixed-run.json")
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var snapshot domain.RunSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if got := len(snapshot.Results); got != 5 {
		t.Fatalf("fixture results = %d, want 5", got)
	}
	document := BuildReport(StoredSnapshot{Snapshot: snapshot}, time.Date(2026, 9, 16, 3, 0, 0, 0, time.UTC), security.DefaultRedactor())
	seen := make(map[domain.CheckerKey]bool)
	for _, result := range document.Results {
		seen[result.CheckerKey] = true
	}
	for _, key := range []domain.CheckerKey{domain.CheckerMemory, domain.CheckerActiveDirectory, domain.CheckerOracle, domain.CheckerHardware, domain.CheckerServiceChecks} {
		if !seen[key] {
			t.Errorf("fixture report missing checker %s", key)
		}
	}
}
