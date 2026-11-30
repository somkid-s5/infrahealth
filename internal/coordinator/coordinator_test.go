package coordinator

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
)

type countingRunner struct {
	key       domain.CheckerKey
	active    atomic.Int32
	maxActive atomic.Int32
	delay     time.Duration
	failID    string
	block     <-chan struct{}
}

func (r *countingRunner) Key() domain.CheckerKey { return r.key }

func (r *countingRunner) Run(ctx context.Context, request domain.RunRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
	active := r.active.Add(1)
	for {
		previous := r.maxActive.Load()
		if active <= previous || r.maxActive.CompareAndSwap(previous, active) {
			break
		}
	}
	defer r.active.Add(-1)
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
		}
	}
	if r.delay > 0 {
		timer := time.NewTimer(r.delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
		}
	}
	if request.Target.ID == r.failID {
		return domain.Result{}, errors.New("synthetic transport failure")
	}
	return domain.Result{Status: domain.StatusOK, Summary: "completed", StartedAt: time.Now(), CompletedAt: time.Now()}, nil
}

func testTarget(id string, key domain.CheckerKey) domain.Target {
	return domain.Target{ID: id, Name: id, CheckerKey: key, Endpoint: "192.0.2.1", Enabled: true}
}

func TestRunAllCapsGlobalConcurrencyAndSortsResults(t *testing.T) {
	runner := &countingRunner{key: domain.CheckerMemory, delay: 5 * time.Millisecond}
	targets := []domain.Target{
		testTarget("target-04", domain.CheckerMemory), testTarget("target-01", domain.CheckerMemory),
		testTarget("target-03", domain.CheckerMemory), testTarget("target-02", domain.CheckerMemory),
	}
	coordinator := New(Config{MaxCheckerWorkers: 2, DefaultTargetWorkers: 4})
	result, err := coordinator.RunAll(context.Background(), RunAllRequest{RunID: "run-concurrency", Targets: targets, Checkers: []TargetRunner{runner}}, nil)
	if err != nil {
		t.Fatalf("RunAll() error = %v", err)
	}
	if got := runner.maxActive.Load(); got > 2 {
		t.Fatalf("max concurrent checker calls = %d, want <= 2", got)
	}
	for i, targetID := range []string{"target-01", "target-02", "target-03", "target-04"} {
		if result.Snapshot.Results[i].TargetID != targetID {
			t.Fatalf("result[%d].TargetID = %q, want %q", i, result.Snapshot.Results[i].TargetID, targetID)
		}
	}
	if result.Snapshot.Run.OverallStatus != domain.StatusOK {
		t.Fatalf("overall status = %s, want OK", result.Snapshot.Run.OverallStatus)
	}
}

func TestRunAllRespectsPerCheckerTargetPool(t *testing.T) {
	runner := &countingRunner{key: domain.CheckerMemory, delay: 5 * time.Millisecond}
	targets := make([]domain.Target, 0, 5)
	for i := 0; i < 5; i++ {
		targets = append(targets, testTarget("memory-"+string(rune('a'+i)), domain.CheckerMemory))
	}
	coordinator := New(Config{MaxCheckerWorkers: 5, DefaultTargetWorkers: 3, TargetWorkers: map[domain.CheckerKey]int{domain.CheckerMemory: 1}})
	if _, err := coordinator.RunAll(context.Background(), RunAllRequest{RunID: "run-pool", Targets: targets, Checkers: []TargetRunner{runner}}, nil); err != nil {
		t.Fatalf("RunAll() error = %v", err)
	}
	if got := runner.maxActive.Load(); got != 1 {
		t.Fatalf("max per-checker concurrency = %d, want 1", got)
	}
}

func TestRunAllFailureIsolatedAndProgressIsUnified(t *testing.T) {
	runner := &countingRunner{key: domain.CheckerMemory, failID: "bad"}
	var eventsMu sync.Mutex
	var events []ProgressEvent
	result, err := New(Config{}).RunAll(context.Background(), RunAllRequest{
		RunID: "run-failure", Targets: []domain.Target{testTarget("bad", domain.CheckerMemory), testTarget("good", domain.CheckerMemory)}, Checkers: []TargetRunner{runner},
	}, func(event ProgressEvent) { eventsMu.Lock(); events = append(events, event); eventsMu.Unlock() })
	if err != nil {
		t.Fatalf("RunAll() error = %v", err)
	}
	if len(result.Snapshot.Results) != 2 || result.PartialFailures != 1 {
		t.Fatalf("results/failures = %d/%d, want 2/1", len(result.Snapshot.Results), result.PartialFailures)
	}
	if result.Snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("failed result status = %s, want UNKNOWN", result.Snapshot.Results[0].Status)
	}
	if result.Snapshot.Results[1].Status != domain.StatusOK {
		t.Fatalf("successful result status = %s, want OK", result.Snapshot.Results[1].Status)
	}
	if result.Snapshot.Run.OverallStatus != domain.StatusUnknown {
		t.Fatalf("overall status = %s, want UNKNOWN", result.Snapshot.Run.OverallStatus)
	}
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if len(events) < 4 || events[0].Phase != "QUEUED" || events[len(events)-1].Phase != "COMPLETED" || events[len(events)-1].Completed != 2 {
		t.Fatalf("unified progress missing final counters: %#v", events)
	}
}

func TestRunAllCancellationFinalizesQueuedAndRunningTargets(t *testing.T) {
	started := make(chan struct{})
	runner := TargetRunnerFunc{KeyValue: domain.CheckerMemory, RunFunc: func(ctx context.Context, request domain.RunRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-ctx.Done()
		return domain.Result{Status: domain.StatusOK, Summary: "late result"}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan RunAllResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, err := New(Config{MaxCheckerWorkers: 1, DefaultTargetWorkers: 1}).RunAll(ctx, RunAllRequest{
			RunID: "run-cancel", Targets: []domain.Target{testTarget("first", domain.CheckerMemory), testTarget("second", domain.CheckerMemory)}, Checkers: []TargetRunner{runner},
		}, nil)
		done <- result
		errCh <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("checker did not start")
	}
	cancel()
	select {
	case result := <-done:
		if err := <-errCh; err != nil {
			t.Fatalf("RunAll() error = %v", err)
		}
		if !result.Cancelled || result.Snapshot.Run.State != domain.RunCancelled {
			t.Fatalf("cancelled state = %v/%s, want true/CANCELLED", result.Cancelled, result.Snapshot.Run.State)
		}
		for _, item := range result.Snapshot.Results {
			if item.Status != domain.StatusUnknown || item.Summary != "Cancelled by operator" {
				t.Fatalf("cancelled result = %#v, want UNKNOWN with cancellation reason", item)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("RunAll did not finalize after cancellation")
	}
}

func TestRunAllRejectsOverlappingTarget(t *testing.T) {
	release := make(chan struct{})
	runner := TargetRunnerFunc{KeyValue: domain.CheckerMemory, RunFunc: func(ctx context.Context, _ domain.RunRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return domain.Result{Status: domain.StatusOK, Summary: "done"}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		_, _ = New(Config{}).RunAll(ctx, RunAllRequest{RunID: "run-one", Targets: []domain.Target{testTarget("same", domain.CheckerMemory)}, Checkers: []TargetRunner{runner}}, nil)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for len(New(Config{}).ActiveTargetIDs()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	// Use a shared coordinator for the actual overlap assertion; the first
	// invocation above demonstrates the adapter shape but cannot share state.
	close(release)
	<-done

	shared := New(Config{})
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	started := make(chan struct{})
	blocking := TargetRunnerFunc{KeyValue: domain.CheckerMemory, RunFunc: func(ctx context.Context, _ domain.RunRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		close(started)
		<-ctx.Done()
		return domain.Result{}, nil
	}}
	firstDone := make(chan struct{})
	go func() { _, _ = shared.RunAll(ctx2, RunAllRequest{RunID: "run-shared", Targets: []domain.Target{testTarget("same", domain.CheckerMemory)}, Checkers: []TargetRunner{blocking}}, nil); close(firstDone) }()
	<-started
	if _, err := shared.RunAll(context.Background(), RunAllRequest{RunID: "run-conflict", Targets: []domain.Target{testTarget("same", domain.CheckerMemory)}, Checkers: []TargetRunner{blocking}}, nil); !errors.Is(err, ErrTargetBusy) {
		t.Fatalf("overlap error = %v, want ErrTargetBusy", err)
	}
	cancel2()
	<-firstDone
}
