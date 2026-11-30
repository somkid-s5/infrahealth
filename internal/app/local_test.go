package app

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/persistence"
)

func createLocalTestRun(t *testing.T, store *persistence.Store) domain.Run {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	target := domain.Target{ID: "local-target", Name: "Local test", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true, Configuration: map[string]string{}, Transport: domain.DefaultTransportPolicy(), CreatedAt: now, UpdatedAt: now}
	if err := store.SaveTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	run := domain.Run{ID: "local-run", Scope: domain.ScopeTarget, State: domain.RunQueued, StartedAt: now, OverallStatus: domain.StatusUnknown, TargetIDs: []string{target.ID}}
	if err := store.CreateRun(ctx, run, []domain.Target{target}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkRunRunning(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestLocalServiceSecondInstancePreservesRunningResults(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "local.db")
	_, first, err := NewLocalService(ctx, path, "unused")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	run := createLocalTestRun(t, first)
	_, second, err := NewLocalService(ctx, filepath.Join(filepath.Dir(path), ".", "local.db"), "unused")
	if err == nil {
		second.Close()
		t.Fatal("second instance opened the active database")
	}
	snapshot, err := first.GetRun(ctx, run.ID)
	if err != nil || snapshot.Run.State != domain.RunRunning {
		t.Fatalf("live run changed: %v, %v", snapshot.Run.State, err)
	}
	result := domain.Result{RunID: run.ID, TargetID: run.TargetIDs[0], CheckerKey: domain.CheckerDeterministic, Status: domain.StatusOK, Summary: "Completed by original instance", StartedAt: run.StartedAt, CompletedAt: time.Now().UTC()}
	if err := first.FinalizeRun(ctx, run.ID, domain.RunCompleted, []domain.Result{result}, result.CompletedAt); err != nil {
		t.Fatal(err)
	}
	snapshot, err = first.GetRun(ctx, run.ID)
	if err != nil || snapshot.Run.OverallStatus != domain.StatusOK {
		t.Fatalf("original result lost: %v, %v", snapshot, err)
	}
}

func TestLocalServiceDifferentDatabasesAndReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	_, first, err := NewLocalService(ctx, filepath.Join(dir, "one.db"), "unused")
	if err != nil {
		t.Fatal(err)
	}
	run := createLocalTestRun(t, first)
	_, other, err := NewLocalService(ctx, filepath.Join(dir, "two.db"), "unused")
	if err != nil {
		first.Close()
		t.Fatal(err)
	}
	defer other.Close()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened, err := NewLocalService(ctx, filepath.Join(dir, "one.db"), "unused")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	snapshot, err := reopened.GetRun(ctx, run.ID)
	if err != nil || snapshot.Run.State != domain.RunInterrupted {
		t.Fatalf("abandoned run not recovered: %v, %v", snapshot.Run.State, err)
	}
}

func TestLocalServiceProcessHelper(t *testing.T) {
	path := os.Getenv("INFRAHEALTH_LOCK_TEST_DB")
	if path == "" {
		return
	}
	_, store, err := NewLocalService(context.Background(), path, "unused")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	createLocalTestRun(t, store)
	_, _ = os.Stdout.WriteString("ready\n")
	for {
		time.Sleep(time.Hour)
	}
}

func TestLocalServiceCrossProcessLockAndCrashRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process.db")
	command := exec.Command(os.Args[0], "-test.run=^TestLocalServiceProcessHelper$")
	command.Env = append(os.Environ(), "INFRAHEALTH_LOCK_TEST_DB="+path)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = command.Process.Kill(); _ = command.Wait() })
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(stdout).ReadString('\n'); ready <- line }()
	select {
	case line := <-ready:
		if line != "ready\n" {
			t.Fatalf("child failed to start: %q", line)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("child startup timed out")
	}
	_, duplicate, err := NewLocalService(context.Background(), path, "unused")
	if err == nil {
		duplicate.Close()
		t.Fatal("another process's live database was opened")
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = command.Wait()
	_, recovered, err := NewLocalService(context.Background(), path, "unused")
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	snapshot, err := recovered.GetRun(context.Background(), "local-run")
	if err != nil || snapshot.Run.State != domain.RunInterrupted || len(snapshot.Results) != 1 || snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("crash recovery failed: %v, %v", snapshot, err)
	}
}
