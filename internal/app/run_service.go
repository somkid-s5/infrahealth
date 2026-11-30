package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
	"github.com/infrahealth/desktop/internal/security"
)

func (s *Service) TestConnection(ctx context.Context, targetID string) (domain.ConnectionResult, error) {
	target, err := s.store.GetTarget(ctx, targetID)
	if err != nil {
		return domain.ConnectionResult{Status: domain.StatusUnknown, Summary: "Target was not found", CheckedAt: s.now()}, err
	}
	if target.CheckerKey == domain.CheckerOracle {
		resolvedTarget, resolveErr := s.resolveOracleSSHCredentialProfile(ctx, target)
		if resolveErr != nil {
			return domain.ConnectionResult{Status: domain.StatusUnknown, Summary: "Credential Profile material is unavailable", CapabilityCode: "credential_unavailable", CollectionMethod: "credential provider diagnostics", CheckedAt: s.now()}, nil
		}
		target = resolvedTarget
	}
	if checker, ok := s.checkers[target.CheckerKey]; ok {
		var material credential.Material
		if target.CredentialProfileID != "" {
			profile, profileErr := s.store.GetCredentialProfile(ctx, target.CredentialProfileID)
			if profileErr != nil || strings.TrimSpace(profile.ProviderRef) == "" {
				return domain.ConnectionResult{
					Status:           domain.StatusUnknown,
					Summary:          "Credential Profile material is unavailable",
					CapabilityCode:   "credential_unavailable",
					CollectionMethod: "credential provider diagnostics",
					CheckedAt:        s.now(),
				}, nil
			}
			material, err = s.credentials.Get(ctx, profile.ProviderRef)
			if err != nil {
				return domain.ConnectionResult{
					Status:           domain.StatusUnknown,
					Summary:          "Credential Profile material is unavailable",
					CapabilityCode:   "credential_unavailable",
					CollectionMethod: "credential provider diagnostics",
					CheckedAt:        s.now(),
				}, nil
			}
		}
		if credentialed, ok := checker.(credentialedChecker); ok {
			result := credentialed.TestConnectionWithCredentials(ctx, target, material)
			result.Status = domain.NormalizeStatus(result.Status)
			if result.CheckedAt.IsZero() {
				result.CheckedAt = s.now()
			}
			return result, nil
		}
		result := checker.TestConnection(ctx, target)
		result.Status = domain.NormalizeStatus(result.Status)
		if result.CheckedAt.IsZero() {
			result.CheckedAt = s.now()
		}
		return result, nil
	}
	return domain.ConnectionResult{Status: domain.StatusUnknown, Summary: "Health Checker capability is not available", CapabilityCode: "checker_unavailable", CheckedAt: s.now()}, nil
}

// resolveOracleSSHCredentialProfile keeps persisted Oracle configuration in
// terms of the user-facing Credential Profile ID while passing only the
// provider reference across the worker boundary.
func (s *Service) resolveOracleSSHCredentialProfile(ctx context.Context, target domain.Target) (domain.Target, error) {
	if target.CheckerKey != domain.CheckerOracle || target.Configuration == nil {
		return target, nil
	}
	configuration := cloneStringMap(target.Configuration)
	keys := []string{"sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"}
	references := make([]string, 0, len(keys))
	for _, key := range keys {
		if reference := strings.TrimSpace(configuration[key]); reference != "" {
			references = append(references, reference)
		}
	}
	if len(references) == 0 {
		return target, nil
	}
	profiles, err := s.store.ListCredentialProfiles(ctx)
	if err != nil {
		return domain.Target{}, errors.New("Oracle SSH Credential Profile is unavailable")
	}
	var selected *domain.CredentialProfile
	for _, reference := range references {
		var matched *domain.CredentialProfile
		for index := range profiles {
			profile := &profiles[index]
			if profile.ID == reference || (profile.ProviderRef != "" && profile.ProviderRef == reference) {
				if matched != nil && matched.ID != profile.ID {
					return domain.Target{}, errors.New("Oracle SSH Credential Profile reference is ambiguous")
				}
				matched = profile
			}
		}
		if matched == nil || strings.TrimSpace(matched.ProviderRef) == "" {
			return domain.Target{}, errors.New("Oracle SSH Credential Profile is unavailable")
		}
		if selected != nil && selected.ID != matched.ID {
			return domain.Target{}, errors.New("Oracle SSH Credential Profile references conflict")
		}
		selected = matched
	}
	if selected == nil {
		return domain.Target{}, errors.New("Oracle SSH Credential Profile is unavailable")
	}
	for _, key := range keys {
		delete(configuration, key)
	}
	configuration["sshCredentialProfileID"] = selected.ProviderRef
	target.Configuration = configuration
	return target, nil
}

func (s *Service) StartRun(ctx context.Context, plan RunPlan, onProgress func(domain.ProgressEvent)) (domain.RunSnapshot, error) {
	return s.startRun(ctx, plan, onProgress, s.store.GetRun)
}

// StartRunForDisplay returns just the completion state and result summaries.
// The persisted snapshot and explicit report exports retain full detail.
func (s *Service) StartRunForDisplay(ctx context.Context, plan RunPlan, onProgress func(domain.ProgressEvent)) (domain.RunSnapshot, error) {
	read := s.store.GetRun
	if store, ok := s.store.(interface {
		GetRunSummary(context.Context, string) (domain.RunSnapshot, error)
	}); ok {
		read = store.GetRunSummary
	}
	snapshot, err := s.startRun(ctx, plan, onProgress, read)
	if err != nil {
		return domain.RunSnapshot{}, err
	}
	snapshot.Targets = nil
	results := make([]domain.Result, len(snapshot.Results))
	for index, result := range snapshot.Results {
		results[index] = domain.Result{RunID: result.RunID, TargetID: result.TargetID, CheckerKey: result.CheckerKey,
			Status: result.Status, Summary: result.Summary, Partial: result.Partial}
	}
	snapshot.Results = results
	return snapshot, nil
}

func (s *Service) startRun(ctx context.Context, plan RunPlan, onProgress func(domain.ProgressEvent), readRun func(context.Context, string) (domain.RunSnapshot, error)) (domain.RunSnapshot, error) {
	if plan.Scope == "" {
		plan.Scope = domain.ScopeTarget
	}
	switch plan.Scope {
	case domain.ScopeTarget:
		if len(plan.TargetIDs) != 1 || strings.TrimSpace(plan.TargetIDs[0]) == "" {
			return domain.RunSnapshot{}, errors.New("exactly one Target ID is required for a Target Morning Run")
		}
		if plan.CheckerKey != "" {
			return domain.RunSnapshot{}, errors.New("a Target Morning Run cannot include a Health Checker selector")
		}
	case domain.ScopeChecker:
		if !plan.CheckerKey.Valid() {
			return domain.RunSnapshot{}, errors.New("a supported Health Checker is required for a Checker Morning Run")
		}
		if len(plan.TargetIDs) != 0 {
			return domain.RunSnapshot{}, errors.New("a Checker Morning Run cannot include Target IDs")
		}
	case domain.ScopeAll:
		if len(plan.TargetIDs) != 0 || plan.CheckerKey != "" {
			return domain.RunSnapshot{}, errors.New("an All Targets Morning Run cannot include Target or Health Checker selectors")
		}
	default:
		return domain.RunSnapshot{}, fmt.Errorf("unsupported Morning Run scope %q", plan.Scope)
	}

	runID := domain.NewID("run")
	targets, err := s.selectAndReserveTargets(ctx, runID, plan)
	if err != nil {
		return domain.RunSnapshot{}, err
	}
	defer s.releaseTargets(targets)

	run := domain.Run{ID: runID, Scope: plan.Scope, State: domain.RunQueued, StartedAt: s.now(), OverallStatus: domain.StatusUnknown, TargetIDs: targetIDs(targets)}
	if err := s.store.CreateRun(ctx, run, targets); err != nil {
		return domain.RunSnapshot{}, err
	}
	if err := s.store.MarkRunRunning(ctx, runID); err != nil {
		return domain.RunSnapshot{}, err
	}
	s.recordActivity(report.ActivityEvent{Kind: "run.started", Title: "Morning Run started", Detail: fmt.Sprintf("%d Target(s)", len(targets)), RunID: runID, At: run.StartedAt})
	if s.workers == nil {
		results := make([]domain.Result, 0, len(targets))
		for _, target := range targets {
			results = append(results, domain.UnknownResult(runID, target, "No worker runner is configured", s.now()))
		}
		state := domain.RunFailed
		if err := s.store.FinalizeRun(ctx, runID, state, results, s.now()); err != nil {
			return domain.RunSnapshot{}, err
		}
		s.recordActivity(report.ActivityEvent{Kind: "run.failed", Title: "Morning Run failed", Detail: "No worker runner is configured", RunID: runID, At: s.now()})
		return readRun(ctx, runID)
	}

	runContext := ctx
	timeout := s.defaultTimeout
	if plan.Timeout > 0 {
		timeout = time.Duration(plan.Timeout) * time.Millisecond
	}
	results := make(chan domain.Result, len(targets))
	var wg sync.WaitGroup
	semaphore := make(chan struct{}, 5)
	var progressMu sync.Mutex
	completedTargets := make(map[string]struct{}, len(targets))
	partialFailures := 0
	emitProgress := func(event domain.ProgressEvent, target domain.Target) {
		if onProgress == nil {
			return
		}
		progressMu.Lock()
		if event.RunID == "" {
			event.RunID = runID
		}
		if event.TargetID == "" {
			event.TargetID = target.ID
		}
		if event.CheckerKey == "" {
			event.CheckerKey = target.CheckerKey
		}
		if event.TargetName == "" {
			event.TargetName = target.Name
		}
		event.Total = len(targets)
		event.Completed = len(completedTargets)
		event.Remaining = len(targets) - event.Completed
		event.PartialFailures = partialFailures
		if event.Percent <= 0 && event.Total > 0 {
			event.Percent = event.Completed * 100 / event.Total
		}
		if event.At.IsZero() {
			event.At = s.now()
		}
		progressMu.Unlock()
		onProgress(event)
	}
	recordProgress := func(target domain.Target, result domain.Result, runErr error) {
		progressMu.Lock()
		if _, recorded := completedTargets[target.ID]; !recorded {
			completedTargets[target.ID] = struct{}{}
			if runErr != nil || domain.NormalizeStatus(result.Status) == domain.StatusUnknown {
				partialFailures++
			}
		}
		event := domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: runID, TargetID: target.ID, TargetName: target.Name, CheckerKey: target.CheckerKey, Phase: "COMPLETED", Message: result.Summary, Percent: (len(completedTargets) * 100) / len(targets), Status: domain.NormalizeStatus(result.Status), At: s.now()}
		progressMu.Unlock()
		emitProgress(event, target)
	}
	for _, target := range targets {
		target := target
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
			case <-runContext.Done():
				result := domain.UnknownResult(runID, target, "Cancelled by operator", s.now())
				recordProgress(target, result, runContext.Err())
				results <- result
				return
			}
			defer func() { <-semaphore }()
			targetTimeout := targetExecutionTimeout(target, timeout)
			targetContext, cancel := context.WithTimeout(runContext, targetTimeout)
			defer cancel()
			resolvedTarget, resolveErr := target, error(nil)
			if target.CheckerKey == domain.CheckerOracle {
				resolvedTarget, resolveErr = s.resolveOracleSSHCredentialProfile(targetContext, target)
			}
			if resolveErr != nil {
				result := domain.UnknownResult(runID, target, "Credential Profile material is unavailable", s.now())
				recordProgress(target, result, resolveErr)
				results <- result.Safe()
				return
			}
			request := domain.WorkerRequest{ProtocolVersion: domain.WorkerProtocol, RequestID: domain.NewID("request"), Run: domain.RunRequest{RunID: runID, Target: resolvedTarget, TimeoutMS: targetTimeout.Milliseconds()}}
			if target.CredentialProfileID != "" {
				profile, profileErr := s.store.GetCredentialProfile(runContext, target.CredentialProfileID)
				if profileErr != nil || strings.TrimSpace(profile.ProviderRef) == "" {
					result := domain.UnknownResult(runID, target, "Credential Profile material is unavailable", s.now())
					recordProgress(target, result, profileErr)
					results <- result.Safe()
					return
				}
				// A provider reference is safe to cross the private worker
				// boundary; secret material never enters the request.
				request.Run.CredentialRef = profile.ProviderRef
			}
			result, runErr := s.runWorkerWithRetry(runContext, request, targetTimeout, func(event domain.ProgressEvent) {
				emitProgress(event, target)
			})
			if runErr != nil && result.Status == "" {
				reason := "Checker execution failed"
				if detail := security.DefaultRedactor().String(runErr.Error()); strings.TrimSpace(detail) != "" {
					reason += ": " + detail
				}
				result = domain.UnknownResult(runID, target, reason, s.now())
			}
			if result.RunID == "" {
				result.RunID = runID
			}
			if result.TargetID == "" {
				result.TargetID = target.ID
			}
			recordProgress(target, result, runErr)
			results <- result.Safe()
		}()
	}
	wg.Wait()
	close(results)
	finalResults := make([]domain.Result, 0, len(targets))
	for result := range results {
		finalResults = append(finalResults, result)
	}
	state := domain.RunCompleted
	if ctx.Err() != nil {
		state = domain.RunCancelled
	}
	// A cancelled operator context must not abort local finalization. The
	// workers have already been stopped; persistence needs a short independent
	// context so unfinished work is honestly recorded as UNKNOWN.
	persistContext, cancelPersist := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelPersist()
	if err := s.store.FinalizeRun(persistContext, runID, state, finalResults, s.now()); err != nil {
		return domain.RunSnapshot{}, err
	}
	if err := s.store.ApplyRetention(persistContext, s.now()); err != nil {
		return domain.RunSnapshot{}, err
	}
	finishedKind := "run.completed"
	finishedTitle := "Morning Run completed"
	if state == domain.RunCancelled {
		finishedKind = "run.cancelled"
		finishedTitle = "Morning Run cancelled"
	} else if state == domain.RunFailed {
		finishedKind = "run.failed"
		finishedTitle = "Morning Run failed"
	}
	s.recordActivity(report.ActivityEvent{Kind: finishedKind, Title: finishedTitle, Detail: string(state), RunID: runID, At: s.now()})
	return readRun(persistContext, runID)
}

const (
	oracleMinimumRunTimeout    = 6 * time.Minute
	oracleMaximumRunTimeout    = 30 * time.Minute
	oracleOperationCountBudget = 12
)

// targetExecutionTimeout keeps the worker alive long enough for a complete
// Oracle collection. Oracle's configured timeout is per listener, SQL, or SSH
// operation, matching the legacy checker; the overall target run must cover a
// sequence of those bounded operations instead of expiring after one timeout.
func targetExecutionTimeout(target domain.Target, requested time.Duration) time.Duration {
	if target.CheckerKey != domain.CheckerOracle {
		budget := requested
		switch target.CheckerKey {
		case domain.CheckerActiveDirectory:
			if budget < 2*time.Minute {
				budget = 2 * time.Minute
			}
		case domain.CheckerMemory:
			if budget < time.Minute {
				budget = time.Minute
			}
		case domain.CheckerHardware:
			platform := strings.ToLower(strings.TrimSpace(target.Configuration["platform"]))
			if (platform == "hpe-primera" || platform == "hpe-3par") && target.Transport.SSHFingerprint != "" && budget < 130*time.Second {
				budget = 130 * time.Second
			}
			if platform == "redfish" || platform == "ilo-redfish" || platform == "xcc-redfish" || platform == "oracle-ilom" || platform == "ilom" {
				seconds, err := strconv.Atoi(target.Configuration["timeoutSeconds"])
				if err != nil || seconds <= 0 {
					seconds = 20
				}
				if seconds > 200 {
					seconds = 200
				}
				factor := 3
				if platform == "xcc-redfish" {
					factor = 9
				}
				if collectionBudget := time.Duration(seconds)*time.Duration(factor)*time.Second + 10*time.Second; collectionBudget > budget {
					budget = collectionBudget
				}
			}
		}
		if seconds, err := strconv.Atoi(target.Configuration["timeoutSeconds"]); err == nil && seconds > 0 && seconds <= 1800 {
			if configured := time.Duration(seconds)*time.Second + 10*time.Second; configured > budget {
				budget = configured
			}
		}
		return budget
	}
	budget := oracleMinimumRunTimeout
	if seconds, err := strconv.Atoi(strings.TrimSpace(target.Configuration["timeoutSeconds"])); err == nil && seconds > 0 {
		maxSecondsPerOperation := int((oracleMaximumRunTimeout / time.Second) / oracleOperationCountBudget)
		if seconds > maxSecondsPerOperation {
			budget = oracleMaximumRunTimeout
		} else if operationBudget := time.Duration(seconds) * time.Second * oracleOperationCountBudget; operationBudget > budget {
			budget = operationBudget
		}
	}
	if requested > budget {
		return requested
	}
	return budget
}

func (s *Service) selectAndReserveTargets(ctx context.Context, runID string, plan RunPlan) ([]domain.Target, error) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	targets, err := s.selectTargets(ctx, plan)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, errors.New("no enabled Targets match the Morning Run")
	}
	if err := s.reserveTargets(runID, targets); err != nil {
		return nil, err
	}
	return targets, nil
}
