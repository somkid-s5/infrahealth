package app

import (
	"context"
	"github.com/infrahealth/desktop/internal/domain"
	"testing"
	"time"
)

func TestRunRecoversWorkerTimeoutWithoutSavingIntermediateUnknown(t *testing.T) {
	calls := 0
	service, store, _ := newServiceTest(t, workerFunc(func(ctx context.Context, r domain.WorkerRequest, sink func(domain.ProgressEvent)) (domain.Result, error) {
		calls++
		if calls == 1 {
			return domain.Result{Status: domain.StatusUnknown, Summary: "Worker timed out"}, context.DeadlineExceeded
		}
		if ctx.Err() != nil {
			t.Fatal("retry reused expired context")
		}
		return domain.Result{RunID: r.Run.RunID, TargetID: r.Run.Target.ID, CheckerKey: r.Run.Target.CheckerKey, Status: domain.StatusOK}, nil
	}))
	target, _, err := service.SaveTarget(context.Background(), TargetInput{Name: "transient", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := service.StartRun(context.Background(), RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(snap.Results) != 1 || snap.Results[0].Status != domain.StatusOK {
		t.Fatalf("attempts=%d results=%+v", calls, snap.Results)
	}
	persisted, err := store.GetRun(context.Background(), snap.Run.ID)
	if err != nil || len(persisted.Results) != 1 || persisted.Results[0].Status != domain.StatusOK {
		t.Fatalf("intermediate UNKNOWN persisted: %+v %v", persisted, err)
	}
}
func TestWorkerBudgetCoversSlowWindowsCollection(t *testing.T) {
	for _, item := range []struct {
		key  domain.CheckerKey
		want time.Duration
	}{{domain.CheckerActiveDirectory, 2 * time.Minute}, {domain.CheckerMemory, time.Minute}} {
		if got := targetExecutionTimeout(domain.Target{CheckerKey: item.key}, 30*time.Second); got < item.want {
			t.Fatalf("%s budget=%s want >=%s", item.key, got, item.want)
		}
	}
}

func TestPersistentWorkerTimeoutStopsAfterTwoAttempts(t *testing.T) {
	calls := 0
	service, _, _ := newServiceTest(t, workerFunc(func(context.Context, domain.WorkerRequest, func(domain.ProgressEvent)) (domain.Result, error) {
		calls++
		return domain.Result{Status: domain.StatusUnknown, Summary: "Worker timed out"}, context.DeadlineExceeded
	}))
	result, err := service.runWorkerWithRetry(context.Background(), domain.WorkerRequest{}, time.Second, nil)
	if calls != 2 || err == nil || result.Status != domain.StatusUnknown {
		t.Fatalf("calls=%d status=%s err=%v", calls, result.Status, err)
	}
}

func TestCancelledWorkerIsNotRetried(t *testing.T) {
	calls := 0
	service, _, _ := newServiceTest(t, workerFunc(func(context.Context, domain.WorkerRequest, func(domain.ProgressEvent)) (domain.Result, error) {
		calls++
		return domain.Result{Status: domain.StatusUnknown}, context.Canceled
	}))
	_, _ = service.runWorkerWithRetry(context.Background(), domain.WorkerRequest{}, time.Second, nil)
	if calls != 1 {
		t.Fatalf("cancellation triggered %d attempts", calls)
	}
}
