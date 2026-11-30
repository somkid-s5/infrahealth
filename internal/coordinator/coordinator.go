// Package coordinator owns the application-side Run All policy.
//
// It deliberately depends only on domain contracts. A Wails service can adapt
// the returned snapshot and progress stream to SQLite and the frontend, while
// a worker-process implementation can be supplied through TargetRunner.
package coordinator

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
)

const (
	// MaxCheckerWorkers is a release invariant. A caller may choose a smaller
	// limit for a constrained workstation, but never a larger one.
	MaxCheckerWorkers = 5
	// DefaultTargetWorkersPerChecker keeps a checker from creating an
	// unbounded target fan-out. The global worker limit remains authoritative.
	DefaultTargetWorkersPerChecker = 1
	DefaultTargetTimeout            = 30 * time.Second
)

var (
	ErrTargetBusy    = errors.New("target already participates in an active run")
	ErrInvalidPlan   = errors.New("invalid run plan")
	ErrDuplicateTarget = errors.New("run plan contains duplicate target")
)

// ProgressEvent is the single progress shape emitted by Run All. It includes
// aggregate counters so the UI does not need to infer progress by polling or
// joining independent checker streams.
type ProgressEvent struct {
	RunID           string             `json:"runID"`
	Phase           string             `json:"phase"`
	CheckerKey      domain.CheckerKey  `json:"checkerKey,omitempty"`
	TargetID        string             `json:"targetID,omitempty"`
	TargetName      string             `json:"targetName,omitempty"`
	Total           int                `json:"total"`
	Completed       int                `json:"completed"`
	Remaining       int                `json:"remaining"`
	Percent         int                `json:"percent"`
	Status          domain.HealthStatus `json:"status,omitempty"`
	PartialFailures int                `json:"partialFailures"`
	Message         string             `json:"message"`
	At              time.Time          `json:"at"`
}

// ProgressSink is intentionally small so it can be adapted to Wails events,
// an IPC event writer, or a test channel.
type ProgressSink func(ProgressEvent)

// TargetRunner is the adapter seam for a worker-backed checker invocation.
// Implementations must not persist state; the coordinator is the owner of
// run lifecycle and the returned result is normalized before persistence.
type TargetRunner interface {
	Key() domain.CheckerKey
	Run(context.Context, domain.RunRequest, func(domain.ProgressEvent)) (domain.Result, error)
}

// TargetRunnerFunc makes small checker/worker adapters easy to compose in the
// application layer and in deterministic tests.
type TargetRunnerFunc struct {
	KeyValue domain.CheckerKey
	RunFunc  func(context.Context, domain.RunRequest, func(domain.ProgressEvent)) (domain.Result, error)
}

func (f TargetRunnerFunc) Key() domain.CheckerKey { return f.KeyValue }

func (f TargetRunnerFunc) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) (domain.Result, error) {
	if f.RunFunc == nil {
		return domain.Result{}, errors.New("checker runner is not configured")
	}
	return f.RunFunc(ctx, request, sink)
}

// DomainCheckerAdapter bridges the foundation domain.Checker interface to the
// error-aware runner seam. Domain checkers that encode failures as UNKNOWN can
// be wired without changing their package contracts.
type DomainCheckerAdapter struct{ Checker domain.Checker }

func (a DomainCheckerAdapter) Key() domain.CheckerKey {
	if a.Checker == nil {
		return ""
	}
	return a.Checker.Metadata().Key
}

func (a DomainCheckerAdapter) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) (domain.Result, error) {
	if a.Checker == nil {
		return domain.Result{}, errors.New("checker is not configured")
	}
	return a.Checker.Run(ctx, request, sink), nil
}

// Config controls bounded execution. Values outside safe bounds are
// normalized by New; the caller cannot accidentally raise the five-worker
// release ceiling.
type Config struct {
	MaxCheckerWorkers          int
	DefaultTargetWorkers      int
	TargetWorkers             map[domain.CheckerKey]int
	DefaultTargetTimeout      time.Duration
	Clock                     func() time.Time
}

func (c Config) normalized() Config {
	if c.MaxCheckerWorkers <= 0 || c.MaxCheckerWorkers > MaxCheckerWorkers {
		c.MaxCheckerWorkers = MaxCheckerWorkers
	}
	if c.DefaultTargetWorkers <= 0 {
		c.DefaultTargetWorkers = DefaultTargetWorkersPerChecker
	}
	if c.DefaultTargetWorkers > c.MaxCheckerWorkers {
		c.DefaultTargetWorkers = c.MaxCheckerWorkers
	}
	if c.DefaultTargetTimeout <= 0 {
		c.DefaultTargetTimeout = DefaultTargetTimeout
	}
	if c.Clock == nil {
		c.Clock = time.Now
	}
	copyLimits := make(map[domain.CheckerKey]int, len(c.TargetWorkers))
	for key, limit := range c.TargetWorkers {
		if limit <= 0 {
			limit = c.DefaultTargetWorkers
		}
		if limit > c.MaxCheckerWorkers {
			limit = c.MaxCheckerWorkers
		}
		copyLimits[key] = limit
	}
	c.TargetWorkers = copyLimits
	return c
}

// RunAllRequest is the application-facing plan for one operator-triggered
// Morning Run. Disabled targets are excluded; target identity is the overlap
// key and must be stable across calls.
type RunAllRequest struct {
	RunID             string
	Targets           []domain.Target
	Checkers          []TargetRunner
	Timeout           time.Duration
	TargetWorkers     map[domain.CheckerKey]int
}

// RunAllResult contains the immutable candidate snapshot and a copy of every
// progress event observed during this invocation. The application can persist
// Snapshot atomically after adapting it to its repository.
type RunAllResult struct {
	Snapshot         domain.RunSnapshot
	Progress         []ProgressEvent
	PartialFailures  int
	Cancelled        bool
}

type Coordinator struct {
	config Config

	mu           sync.Mutex
	activeTarget map[string]string // target ID -> run ID
}

func New(config Config) *Coordinator {
	config = config.normalized()
	return &Coordinator{config: config, activeTarget: make(map[string]string)}
}

// ActiveTargetIDs returns a deterministic view used by the UI to disable only
// controls that would overlap an active run.
func (c *Coordinator) ActiveTargetIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, 0, len(c.activeTarget))
	for id := range c.activeTarget {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (c *Coordinator) CanRun(targetIDs []string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := make(map[string]struct{}, len(targetIDs))
	for _, id := range targetIDs {
		if id == "" {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		if _, busy := c.activeTarget[id]; busy {
			return false
		}
	}
	return true
}

// RunAll executes enabled targets with a global maximum of five active
// checker calls and a separate bounded target pool for each checker key.
// Cancellation is best-effort at the transport boundary, but every task that
// does not finish with a valid result is finalized as UNKNOWN.
func (c *Coordinator) RunAll(ctx context.Context, request RunAllRequest, sink ProgressSink) (RunAllResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c == nil {
		return RunAllResult{}, fmt.Errorf("%w: coordinator is nil", ErrInvalidPlan)
	}

	runID := request.RunID
	if runID == "" {
		runID = domain.NewID("run")
	}
	targets, err := prepareTargets(request.Targets)
	if err != nil {
		return RunAllResult{}, err
	}
	if err := c.reserve(runID, targets); err != nil {
		return RunAllResult{}, err
	}
	defer c.release(runID, targets)

	start := c.config.Clock()
	run := domain.Run{
		ID:        runID,
		Scope:     domain.ScopeAll,
		State:     domain.RunRunning,
		StartedAt: start,
		TargetIDs: targetIDs(targets),
	}
	allProgress := make([]ProgressEvent, 0, len(targets)*2+2)
	var progressMu sync.Mutex
	emit := func(event ProgressEvent) {
		if event.At.IsZero() {
			event.At = c.config.Clock()
		}
		progressMu.Lock()
		allProgress = append(allProgress, event)
		progressMu.Unlock()
		if sink != nil {
			// A UI event subscriber must not be able to crash the coordinator.
			func() {
				defer func() { _ = recover() }()
				sink(event)
			}()
		}
	}

	total := len(targets)
	emit(ProgressEvent{RunID: runID, Phase: "QUEUED", Total: total, Remaining: total, Message: "Morning Run queued"})

	runners := runnerMap(request.Checkers)
	groups := groupTasks(targets, runners)
	timeout := request.Timeout
	if timeout <= 0 {
		timeout = c.config.DefaultTargetTimeout
	}

	globalSlots := make(chan struct{}, c.config.MaxCheckerWorkers)
	results := make(map[string]domain.Result, len(targets))
	var resultsMu sync.Mutex
	partialFailures := 0
	cancelled := false

	record := func(task runTask, result domain.Result, failed, wasCancelled bool) {
		result = normalizeResult(result, runID, task.target, task.startedAt, c.config.Clock())
		resultsMu.Lock()
		results[task.target.ID] = result
		if failed || result.Status == domain.StatusUnknown {
			partialFailures++
		}
		if wasCancelled {
			cancelled = true
		}
		completed := len(results)
		failures := partialFailures
		resultsMu.Unlock()
		emit(ProgressEvent{
			RunID:           runID,
			Phase:           "COMPLETED",
			CheckerKey:      task.target.CheckerKey,
			TargetID:        task.target.ID,
			TargetName:      task.target.Name,
			Total:           total,
			Completed:       completed,
			Remaining:       total - completed,
			Percent:         percent(completed, total),
			Status:          result.Status,
			PartialFailures: failures,
			Message:         result.Summary,
		})
	}

	var groupWG sync.WaitGroup
	for _, group := range groups {
		group := group
		limit := c.targetLimit(request, group.key)
		jobs := make(chan runTask, len(group.tasks))
		for _, task := range group.tasks {
			jobs <- task
		}
		close(jobs)
		groupWG.Add(1)
		go func() {
			defer groupWG.Done()
			var workerWG sync.WaitGroup
			workerWG.Add(limit)
			for i := 0; i < limit; i++ {
				go func() {
					defer workerWG.Done()
					for task := range jobs {
						if runCtxErr(ctx) != nil {
							now := c.config.Clock()
							record(task, domain.UnknownResult(runID, task.target, "Cancelled by operator", now), true, true)
							continue
						}

						if !acquire(ctx, globalSlots) {
							now := c.config.Clock()
							record(task, domain.UnknownResult(runID, task.target, "Cancelled by operator", now), true, true)
							continue
						}
						task.startedAt = c.config.Clock()
						taskStarted := task.startedAt
						resultsMu.Lock()
						completed := len(results)
						failures := partialFailures
						resultsMu.Unlock()
						emit(ProgressEvent{
			RunID: runID, Phase: "RUNNING", CheckerKey: task.target.CheckerKey,
			TargetID: task.target.ID, TargetName: task.target.Name, Total: total,
			Completed: completed, Remaining: total - completed,
			Percent: percent(completed, total),
			PartialFailures: failures, Message: "Checker started",
						})

						targetCtx := ctx
						cancelTarget := func() {}
						if timeout > 0 {
							targetCtx, cancelTarget = context.WithTimeout(ctx, timeout)
						}
						result, runErr := invoke(group.runner, targetCtx, domain.RunRequest{RunID: runID, Target: task.target, TimeoutMS: timeout.Milliseconds()}, func(event domain.ProgressEvent) {
							emit(fromDomainProgress(event, runID, task.target, total, results, &resultsMu, &partialFailures, c.config.Clock))
						})
						cancelTarget()
						release(globalSlots)

						wasCancelled := ctx.Err() != nil
						failed := runErr != nil
						if errors.Is(targetCtx.Err(), context.DeadlineExceeded) {
							result = domain.UnknownResult(runID, task.target, "Target timed out", taskStarted)
							failed = true
						} else if wasCancelled {
							result = domain.UnknownResult(runID, task.target, "Cancelled by operator", c.config.Clock())
							failed = true
						} else if runErr != nil {
							result = domain.UnknownResult(runID, task.target, "Checker execution failed", c.config.Clock())
						}
						record(task, result, failed, wasCancelled)
					}
				}()
			}
			workerWG.Wait()
		}()
	}
	groupWG.Wait()

	resultsMu.Lock()
	if len(results) < total && ctx.Err() != nil {
		cancelled = true
	}
	finalFailures := partialFailures
	resultsMu.Unlock()

	orderedTargets := append([]domain.Target(nil), targets...)
	sort.SliceStable(orderedTargets, func(i, j int) bool {
		if orderedTargets[i].CheckerKey == orderedTargets[j].CheckerKey {
			return orderedTargets[i].ID < orderedTargets[j].ID
		}
		return orderedTargets[i].CheckerKey < orderedTargets[j].CheckerKey
	})
	orderedResults := make([]domain.Result, 0, len(results))
	for _, target := range orderedTargets {
		result, ok := results[target.ID]
		if !ok {
			result = domain.UnknownResult(runID, target, "No result was produced", c.config.Clock())
		}
		orderedResults = append(orderedResults, result.Safe())
	}
	statuses := make([]domain.HealthStatus, 0, len(orderedResults))
	for _, result := range orderedResults {
		statuses = append(statuses, result.Status)
	}
	run.OverallStatus = domain.AggregateStatus(statuses...)
	run.CompletedAt = c.config.Clock()
	if cancelled {
		run.State = domain.RunCancelled
	} else {
		run.State = domain.RunCompleted
	}

	phase := "COMPLETED"
	message := "Morning Run completed"
	if cancelled {
		phase = "CANCELLED"
		message = "Morning Run cancelled; unfinished results are UNKNOWN"
	}
	emit(ProgressEvent{RunID: runID, Phase: phase, Total: total, Completed: len(orderedResults), Remaining: 0, Percent: percent(len(orderedResults), total), Status: run.OverallStatus, PartialFailures: finalFailures, Message: message})

	return RunAllResult{
		Snapshot: domain.RunSnapshot{Run: run, Targets: orderedTargets, Results: orderedResults},
		Progress: append([]ProgressEvent(nil), allProgress...),
		PartialFailures: finalFailures,
		Cancelled: cancelled,
	}, nil
}

type runTask struct {
	target    domain.Target
	startedAt time.Time
}

type taskGroup struct {
	key     domain.CheckerKey
	runner  TargetRunner
	tasks   []runTask
}

func prepareTargets(input []domain.Target) ([]domain.Target, error) {
	targets := make([]domain.Target, 0, len(input))
	seen := make(map[string]struct{}, len(input))
	for _, target := range input {
		if !target.Enabled {
			continue
		}
		if target.ID == "" {
			return nil, fmt.Errorf("%w: Target ID is required", ErrInvalidPlan)
		}
		if _, duplicate := seen[target.ID]; duplicate {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateTarget, target.ID)
		}
		seen[target.ID] = struct{}{}
		targets = append(targets, target)
	}
	sort.SliceStable(targets, func(i, j int) bool {
		if targets[i].CheckerKey == targets[j].CheckerKey {
			return targets[i].ID < targets[j].ID
		}
		return targets[i].CheckerKey < targets[j].CheckerKey
	})
	return targets, nil
}

func (c *Coordinator) reserve(runID string, targets []domain.Target) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, target := range targets {
		if activeRun, busy := c.activeTarget[target.ID]; busy {
			return fmt.Errorf("%w: %s (run %s)", ErrTargetBusy, target.ID, activeRun)
		}
	}
	for _, target := range targets {
		c.activeTarget[target.ID] = runID
	}
	return nil
}

func (c *Coordinator) release(runID string, targets []domain.Target) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, target := range targets {
		if c.activeTarget[target.ID] == runID {
			delete(c.activeTarget, target.ID)
		}
	}
}

func runnerMap(runners []TargetRunner) map[domain.CheckerKey]TargetRunner {
	result := make(map[domain.CheckerKey]TargetRunner, len(runners))
	for _, runner := range runners {
		if runner == nil || runner.Key() == "" {
			continue
		}
		if _, exists := result[runner.Key()]; !exists {
			result[runner.Key()] = runner
		}
	}
	return result
}

func groupTasks(targets []domain.Target, runners map[domain.CheckerKey]TargetRunner) []taskGroup {
	grouped := make(map[domain.CheckerKey][]runTask)
	for _, target := range targets {
		grouped[target.CheckerKey] = append(grouped[target.CheckerKey], runTask{target: target})
	}
	keys := make([]domain.CheckerKey, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	groups := make([]taskGroup, 0, len(keys))
	for _, key := range keys {
		tasks := grouped[key]
		sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].target.ID < tasks[j].target.ID })
		groups = append(groups, taskGroup{key: key, runner: runners[key], tasks: tasks})
	}
	return groups
}

func (c *Coordinator) targetLimit(request RunAllRequest, key domain.CheckerKey) int {
	limit := request.TargetWorkers[key]
	if limit <= 0 {
		limit = c.config.TargetWorkers[key]
	}
	if limit <= 0 {
		limit = c.config.DefaultTargetWorkers
	}
	if limit > c.config.MaxCheckerWorkers {
		limit = c.config.MaxCheckerWorkers
	}
	return limit
}

func targetIDs(targets []domain.Target) []string {
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.ID)
	}
	return ids
}

func acquire(ctx context.Context, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func release(slots chan struct{}) {
	select {
	case <-slots:
	default:
	}
}

func runCtxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

func invoke(runner TargetRunner, ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) (result domain.Result, err error) {
	if runner == nil {
		return domain.Result{}, errors.New("checker runner is not configured")
	}
	defer func() {
		if recover() != nil {
			result = domain.Result{}
			err = errors.New("checker worker crashed")
		}
	}()
	return runner.Run(ctx, request, sink)
}

func normalizeResult(result domain.Result, runID string, target domain.Target, started, completed time.Time) domain.Result {
	result = result.Safe()
	if result.RunID == "" {
		result.RunID = runID
	}
	result.TargetID = target.ID
	result.CheckerKey = target.CheckerKey
	if result.StartedAt.IsZero() {
		result.StartedAt = started
	}
	if result.CompletedAt.IsZero() {
		result.CompletedAt = completed
	}
	if result.DurationMillis <= 0 && !result.CompletedAt.Before(result.StartedAt) {
		result.DurationMillis = result.CompletedAt.Sub(result.StartedAt).Milliseconds()
	}
	return result.Safe()
}

func fromDomainProgress(event domain.ProgressEvent, runID string, target domain.Target, total int, results map[string]domain.Result, resultsMu *sync.Mutex, failures *int, clock func() time.Time) ProgressEvent {
	resultsMu.Lock()
	completed := len(results)
	partialFailures := *failures
	resultsMu.Unlock()
	checker := event.CheckerKey
	if checker == "" {
		checker = target.CheckerKey
	}
	targetID := event.TargetID
	if targetID == "" {
		targetID = target.ID
	}
	message := event.Message
	if message == "" {
		message = "Checker progress"
	}
	return ProgressEvent{
		RunID: runID, Phase: event.Phase, CheckerKey: checker, TargetID: targetID,
		TargetName: target.Name, Total: total, Completed: completed,
		Remaining: total - completed, Percent: percent(completed, total), PartialFailures: partialFailures,
		Message: message, At: event.At,
	}
}

func percent(completed, total int) int {
	if total <= 0 {
		return 0
	}
	if completed < 0 {
		completed = 0
	}
	if completed > total {
		completed = total
	}
	return completed * 100 / total
}
