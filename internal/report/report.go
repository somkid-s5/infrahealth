// Package report provides the integration-side history, Issues, activity, and
// export mapping. It uses repository interfaces so the main integrator can
// connect it to SQLite without making report code own persistence details.
package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/security"
)

const (
	ReportSchemaVersion = 1
	RetentionAge        = 90 * 24 * time.Hour
	RetentionRunLimit   = 500
)

var (
	ErrSnapshotImmutable = errors.New("completed Run Snapshot is immutable")
	ErrSnapshotNotFound  = errors.New("Run Snapshot was not found")
)

type StoredSnapshot struct {
	Snapshot        domain.RunSnapshot
	CheckerPayloads map[string]any `json:"checkerPayloads,omitempty"`
}

// Store is the deliberately small adapter seam for SQLite or a deterministic
// in-memory implementation. Exported files are never part of this interface,
// so retention cannot delete an operator-preserved report.
type Store interface {
	SaveSnapshot(context.Context, StoredSnapshot) error
	GetSnapshot(context.Context, string) (StoredSnapshot, error)
	ListSnapshots(context.Context) ([]StoredSnapshot, error)
	ReplaceSnapshot(context.Context, StoredSnapshot) error
	DeleteSnapshot(context.Context, string) error
	AppendActivity(context.Context, ActivityEvent) error
	ListActivity(context.Context) ([]ActivityEvent, error)
}

type ActivityEvent struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	RunID    string    `json:"runID,omitempty"`
	TargetID string    `json:"targetID,omitempty"`
	At       time.Time `json:"at"`
}

type Service struct {
	store    Store
	clock    func() time.Time
	redactor security.Redactor
}

type Option func(*Service)

func WithClock(clock func() time.Time) Option {
	return func(service *Service) {
		if clock != nil {
			service.clock = clock
		}
	}
}

func WithRedactor(redactor security.Redactor) Option {
	return func(service *Service) { service.redactor = redactor }
}

func NewService(store Store, options ...Option) *Service {
	service := &Service{store: store, clock: time.Now, redactor: security.DefaultRedactor()}
	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	return service
}

func (s *Service) requireStore() error {
	if s == nil || s.store == nil {
		return errors.New("report store is not configured")
	}
	return nil
}

func (s *Service) SaveSnapshot(ctx context.Context, stored StoredSnapshot) error {
	if err := s.requireStore(); err != nil {
		return err
	}
	stored = sanitizeStoredSnapshot(s.redactor, stored)
	return s.store.SaveSnapshot(ctx, stored)
}

func (s *Service) Snapshot(ctx context.Context, runID string) (StoredSnapshot, error) {
	if err := s.requireStore(); err != nil {
		return StoredSnapshot{}, err
	}
	stored, err := s.store.GetSnapshot(ctx, runID)
	if err != nil {
		return StoredSnapshot{}, err
	}
	return sanitizeStoredSnapshot(s.redactor, stored), nil
}

type HistoryFilter struct {
	Scope      domain.RunScope
	TargetID   string
	CheckerKey domain.CheckerKey
	Status     domain.HealthStatus
	Limit      int
	Before     time.Time
}

type StatusCounts struct {
	OK       int `json:"ok"`
	Warning  int `json:"warning"`
	Critical int `json:"critical"`
	Unknown  int `json:"unknown"`
}

type HistoryResult struct {
	TargetID         string              `json:"targetID"`
	TargetName       string              `json:"targetName"`
	CheckerKey       domain.CheckerKey   `json:"checkerKey"`
	Status           domain.HealthStatus `json:"status"`
	Summary          string              `json:"summary"`
	TransportWarning string              `json:"transportWarning,omitempty"`
	StartedAt        time.Time           `json:"startedAt"`
	CompletedAt      time.Time           `json:"completedAt"`
	DurationMillis   int64               `json:"durationMillis"`
	Partial          bool                `json:"partial"`
}

type HistoryRow struct {
	RunID          string              `json:"runID"`
	Scope          domain.RunScope     `json:"scope"`
	State          domain.RunState     `json:"state"`
	OverallStatus  domain.HealthStatus `json:"overallStatus"`
	StartedAt      time.Time           `json:"startedAt"`
	CompletedAt    time.Time           `json:"completedAt"`
	DurationMillis int64               `json:"durationMillis"`
	TargetCount    int                 `json:"targetCount"`
	ResultCount    int                 `json:"resultCount"`
	Partial        bool                `json:"partial"`
	Counts         StatusCounts        `json:"counts"`
	Results        []HistoryResult     `json:"results,omitempty"`
}

func (s *Service) History(ctx context.Context, filter HistoryFilter) ([]HistoryRow, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	stored, err := s.store.ListSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	sortStoredSnapshots(stored)
	rows := make([]HistoryRow, 0, len(stored))
	for _, item := range stored {
		item = sanitizeStoredSnapshot(s.redactor, item)
		results, targetCount := scopedResults(item, filter)
		if len(results) == 0 && targetCount == 0 {
			continue
		}
		row := historyRow(item.Snapshot, results, targetCount)
		if filter.Status != "" && row.OverallStatus != domain.NormalizeStatus(filter.Status) {
			continue
		}
		if !filter.Before.IsZero() && !row.StartedAt.Before(filter.Before) {
			continue
		}
		rows = append(rows, row)
		if filter.Limit > 0 && len(rows) >= filter.Limit {
			break
		}
	}
	return rows, nil
}

func scopedResults(stored StoredSnapshot, filter HistoryFilter) ([]HistoryResult, int) {
	snapshot := stored.Snapshot
	if filter.Scope == domain.ScopeTarget && filter.TargetID == "" {
		return nil, 0
	}
	if filter.Scope == domain.ScopeChecker && filter.CheckerKey == "" {
		return nil, 0
	}
	matchingTargets := make(map[string]domain.Target, len(snapshot.Targets))
	for _, target := range snapshot.Targets {
		if filter.TargetID == "" || target.ID == filter.TargetID {
			matchingTargets[target.ID] = target
		}
	}
	if filter.TargetID != "" {
		if _, ok := matchingTargets[filter.TargetID]; !ok {
			return nil, 0
		}
	}
	results := make([]HistoryResult, 0, len(snapshot.Results))
	for _, result := range snapshot.Results {
		target, ok := matchingTargets[result.TargetID]
		if !ok {
			continue
		}
		if filter.CheckerKey != "" && result.CheckerKey != filter.CheckerKey {
			continue
		}
		results = append(results, HistoryResult{
			TargetID: result.TargetID, TargetName: target.Name,
			CheckerKey: result.CheckerKey, Status: domain.NormalizeStatus(result.Status), Summary: result.Summary,
			TransportWarning: targetTransportWarning(target),
			StartedAt:        result.StartedAt, CompletedAt: result.CompletedAt,
			DurationMillis: result.DurationMillis, Partial: result.Partial,
		})
	}
	if filter.TargetID != "" || filter.CheckerKey != "" {
		return results, len(results)
	}
	return results, len(snapshot.Targets)
}

func historyRow(snapshot domain.RunSnapshot, results []HistoryResult, targetCount int) HistoryRow {
	overall := domain.NormalizeStatus(snapshot.Run.OverallStatus)
	if len(results) > 0 {
		statuses := make([]domain.HealthStatus, 0, len(results))
		for _, result := range results {
			statuses = append(statuses, result.Status)
		}
		overall = domain.AggregateStatus(statuses...)
	}
	row := HistoryRow{
		RunID: snapshot.Run.ID, Scope: snapshot.Run.Scope, State: snapshot.Run.State,
		OverallStatus: overall, StartedAt: snapshot.Run.StartedAt,
		CompletedAt: snapshot.Run.CompletedAt, TargetCount: targetCount, ResultCount: len(results), Results: results,
	}
	if !row.StartedAt.IsZero() && !row.CompletedAt.IsZero() && !row.CompletedAt.Before(row.StartedAt) {
		row.DurationMillis = row.CompletedAt.Sub(row.StartedAt).Milliseconds()
	}
	for _, result := range results {
		switch result.Status {
		case domain.StatusOK:
			row.Counts.OK++
		case domain.StatusWarning:
			row.Counts.Warning++
		case domain.StatusCritical:
			row.Counts.Critical++
		default:
			row.Counts.Unknown++
		}
		row.Partial = row.Partial || result.Partial
	}
	return row
}

type ActiveIssue struct {
	TargetID   string              `json:"targetID"`
	TargetName string              `json:"targetName"`
	CheckerKey domain.CheckerKey   `json:"checkerKey"`
	RunID      string              `json:"runID"`
	Status     domain.HealthStatus `json:"status"`
	Summary    string              `json:"summary"`
	Finding    string              `json:"finding,omitempty"`
	OccurredAt time.Time           `json:"occurredAt"`
	Partial    bool                `json:"partial"`
}

func (s *Service) ActiveIssues(ctx context.Context) ([]ActiveIssue, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	stored, err := s.store.ListSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	latest := make(map[string]latestResult)
	for _, item := range stored {
		if item.Snapshot.Run.State.Active() {
			continue
		}
		item = sanitizeStoredSnapshot(s.redactor, item)
		for _, result := range item.Snapshot.Results {
			candidate := latestResult{result: result, runID: item.Snapshot.Run.ID, at: resultTime(item.Snapshot.Run, result), targetName: targetName(item.Snapshot.Targets, result.TargetID)}
			if previous, ok := latest[result.TargetID]; !ok || later(candidate, previous) {
				latest[result.TargetID] = candidate
			}
		}
	}
	issues := make([]ActiveIssue, 0, len(latest))
	for _, current := range latest {
		status := domain.NormalizeStatus(current.result.Status)
		if status == domain.StatusOK {
			continue
		}
		finding := ""
		if len(current.result.Findings) > 0 {
			finding = current.result.Findings[0].Detail
			if finding == "" {
				finding = current.result.Findings[0].Title
			}
		}
		issues = append(issues, ActiveIssue{
			TargetID: current.result.TargetID, TargetName: current.targetName, CheckerKey: current.result.CheckerKey,
			RunID: current.runID, Status: status, Summary: current.result.Summary, Finding: finding,
			OccurredAt: current.at, Partial: current.result.Partial,
		})
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Status.Severity() != issues[j].Status.Severity() {
			return issues[i].Status.Severity() > issues[j].Status.Severity()
		}
		if issues[i].TargetID != issues[j].TargetID {
			return issues[i].TargetID < issues[j].TargetID
		}
		return issues[i].RunID < issues[j].RunID
	})
	return issues, nil
}

type latestResult struct {
	result     domain.Result
	runID      string
	at         time.Time
	targetName string
}

func resultTime(run domain.Run, result domain.Result) time.Time {
	if !result.CompletedAt.IsZero() {
		return result.CompletedAt
	}
	if !run.CompletedAt.IsZero() {
		return run.CompletedAt
	}
	if !result.StartedAt.IsZero() {
		return result.StartedAt
	}
	return run.StartedAt
}

func later(candidate, previous latestResult) bool {
	if candidate.at.Equal(previous.at) {
		return candidate.runID > previous.runID
	}
	return candidate.at.After(previous.at)
}

func (s *Service) RecordActivity(ctx context.Context, event ActivityEvent) error {
	if err := s.requireStore(); err != nil {
		return err
	}
	event = sanitizeActivity(s.redactor, event)
	if event.At.IsZero() {
		event.At = s.clock()
	}
	if event.ID == "" {
		event.ID = activityID(event)
	}
	return s.store.AppendActivity(ctx, event)
}

func (s *Service) Activity(ctx context.Context, limit int) ([]ActivityEvent, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	events, err := s.store.ListActivity(ctx)
	if err != nil {
		return nil, err
	}
	for i := range events {
		events[i] = sanitizeActivity(s.redactor, events[i])
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].At.Equal(events[j].At) {
			return events[i].ID > events[j].ID
		}
		return events[i].At.After(events[j].At)
	})
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func (s *Service) ApplyRetention(ctx context.Context, now time.Time) ([]string, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = s.clock()
	}
	stored, err := s.store.ListSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	sortStoredSnapshots(stored)
	cutoff := now.Add(-RetentionAge)
	removed := make([]string, 0)
	for index, item := range stored {
		if item.Snapshot.Run.State.Active() {
			continue
		}
		started := item.Snapshot.Run.StartedAt
		tooOld := !started.IsZero() && started.Before(cutoff)
		tooMany := index >= RetentionRunLimit
		if tooOld || tooMany {
			if err := s.store.DeleteSnapshot(ctx, item.Snapshot.Run.ID); err != nil {
				return removed, err
			}
			removed = append(removed, item.Snapshot.Run.ID)
		}
	}
	sort.Strings(removed)
	return removed, nil
}

func (s *Service) RecoverInterrupted(ctx context.Context, now time.Time) ([]StoredSnapshot, error) {
	if err := s.requireStore(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = s.clock()
	}
	stored, err := s.store.ListSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	recovered := make([]StoredSnapshot, 0)
	for _, item := range stored {
		if !item.Snapshot.Run.State.Active() {
			continue
		}
		item = interruptStoredSnapshot(s.redactor, item, now)
		if err := s.store.ReplaceSnapshot(ctx, item); err != nil {
			return recovered, err
		}
		recovered = append(recovered, item)
		_ = s.RecordActivity(ctx, ActivityEvent{Kind: "run.interrupted", Title: "Morning Run interrupted", Detail: "Unfinished results were finalized as UNKNOWN", RunID: item.Snapshot.Run.ID, At: now})
	}
	sort.SliceStable(recovered, func(i, j int) bool { return recovered[i].Snapshot.Run.ID < recovered[j].Snapshot.Run.ID })
	return recovered, nil
}

type ReportDocument struct {
	SchemaVersion int            `json:"schemaVersion"`
	ReportType    string         `json:"reportType"`
	GeneratedAt   time.Time      `json:"generatedAt"`
	Run           ReportRun      `json:"run"`
	Results       []ReportResult `json:"results"`
}

type ReportRun struct {
	ID            string              `json:"id"`
	Scope         domain.RunScope     `json:"scope"`
	State         domain.RunState     `json:"state"`
	OverallStatus domain.HealthStatus `json:"overallStatus"`
	StartedAt     time.Time           `json:"startedAt"`
	CompletedAt   time.Time           `json:"completedAt"`
	TargetCount   int                 `json:"targetCount"`
	ResultCount   int                 `json:"resultCount"`
}

type ReportResult struct {
	SchemaVersion    int                  `json:"schemaVersion"`
	CheckerVersion   string               `json:"checkerVersion"`
	RunID            string               `json:"runID"`
	TargetID         string               `json:"targetID"`
	TargetName       string               `json:"targetName"`
	Endpoint         string               `json:"endpoint,omitempty"`
	CheckerKey       domain.CheckerKey    `json:"checkerKey"`
	Status           domain.HealthStatus  `json:"status"`
	StartedAt        time.Time            `json:"startedAt"`
	CompletedAt      time.Time            `json:"completedAt"`
	DurationMillis   int64                `json:"durationMillis"`
	Summary          string               `json:"summary"`
	Findings         []domain.Finding     `json:"findings,omitempty"`
	Measurements     []domain.Measurement `json:"measurements,omitempty"`
	Evidence         []domain.Evidence    `json:"evidence,omitempty"`
	CollectionMethod string               `json:"collectionMethod,omitempty"`
	TransportWarning string               `json:"transportWarning,omitempty"`
	Partial          bool                 `json:"partial"`
	CheckerPayload   any                  `json:"checkerPayload"`
}

func BuildReport(stored StoredSnapshot, generatedAt time.Time, redactor security.Redactor) ReportDocument {
	stored = sanitizeStoredSnapshot(redactor, stored)
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	targets := stored.Snapshot.Targets
	results := append([]domain.Result(nil), stored.Snapshot.Results...)
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].CheckerKey == results[j].CheckerKey {
			return results[i].TargetID < results[j].TargetID
		}
		return results[i].CheckerKey < results[j].CheckerKey
	})
	document := ReportDocument{
		SchemaVersion: ReportSchemaVersion, ReportType: "morning-run", GeneratedAt: generatedAt,
		Run: ReportRun{ID: stored.Snapshot.Run.ID, Scope: stored.Snapshot.Run.Scope, State: stored.Snapshot.Run.State,
			OverallStatus: domain.NormalizeStatus(stored.Snapshot.Run.OverallStatus), StartedAt: stored.Snapshot.Run.StartedAt,
			CompletedAt: stored.Snapshot.Run.CompletedAt, TargetCount: len(targets), ResultCount: len(results)},
		Results: make([]ReportResult, 0, len(results)),
	}
	for _, result := range results {
		payload, ok := stored.CheckerPayloads[result.TargetID]
		if !ok {
			payload = map[string]any{"measurements": result.Measurements, "evidence": result.Evidence}
		}
		document.Results = append(document.Results, ReportResult{
			SchemaVersion: ResultSchemaVersion, CheckerVersion: result.CheckerVersion, RunID: result.RunID,
			TargetID: result.TargetID, TargetName: targetName(targets, result.TargetID), Endpoint: targetEndpoint(targets, result.TargetID),
			CheckerKey: result.CheckerKey, Status: domain.NormalizeStatus(result.Status), StartedAt: result.StartedAt,
			CompletedAt: result.CompletedAt, DurationMillis: result.DurationMillis, Summary: result.Summary,
			Findings: result.Findings, Measurements: result.Measurements, Evidence: result.Evidence,
			CollectionMethod: result.CollectionMethod, TransportWarning: targetTransportWarning(targetFor(targets, result.TargetID)), Partial: result.Partial,
			CheckerPayload: map[string]any{"version": result.CheckerVersion, "data": redactor.Value(payload)},
		})
	}
	return document
}

func (s *Service) ExportJSON(ctx context.Context, runID string) ([]byte, error) {
	stored, err := s.Snapshot(ctx, runID)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(BuildReport(stored, s.clock(), s.redactor), "", "  ")
}

func (s *Service) ExportHTML(ctx context.Context, runID string) ([]byte, error) {
	stored, err := s.Snapshot(ctx, runID)
	if err != nil {
		return nil, err
	}
	document := BuildReport(stored, s.clock(), s.redactor)
	var builder strings.Builder
	builder.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Infra Health Morning Run</title><style>body{font-family:Segoe UI,Arial,sans-serif;background:#0f1722;color:#e8eef5;margin:2rem}main{max-width:1100px;margin:auto}table{border-collapse:collapse;width:100%;background:#172231}th,td{padding:.65rem;text-align:left;border-bottom:1px solid #2c3b4d}th{color:#9eb0c4;font-size:.75rem;text-transform:uppercase}.OK{color:#52d39b}.WARNING{color:#f2c969}.CRITICAL{color:#f36c7f}.UNKNOWN{color:#b69af7}.muted{color:#9eb0c4}.transport-warning{color:#f2c969;font-size:.9rem}</style></head><body><main>")
	fmt.Fprintf(&builder, "<h1>Infrastructure Health Morning Run</h1><p class=\"muted\">Run %s · %s · %s</p><table><thead><tr><th>Checker</th><th>Target</th><th>Status</th><th>Transport</th><th>Summary</th><th>Duration</th></tr></thead><tbody>", html.EscapeString(document.Run.ID), html.EscapeString(string(document.Run.OverallStatus)), html.EscapeString(document.Run.CompletedAt.Format(time.RFC3339)))
	for _, result := range document.Results {
		transport := ""
		if result.TransportWarning != "" {
			transport = `<span class="transport-warning">⚠ ` + html.EscapeString(result.TransportWarning) + `</span>`
		}
		fmt.Fprintf(&builder, "<tr><td>%s</td><td>%s</td><td class=\"%s\">%s</td><td>%s</td><td>%s</td><td>%d ms</td></tr>", html.EscapeString(string(result.CheckerKey)), html.EscapeString(result.TargetName), html.EscapeString(string(result.Status)), html.EscapeString(string(result.Status)), transport, html.EscapeString(result.Summary), result.DurationMillis)
	}
	builder.WriteString("</tbody></table><p class=\"muted\">Read-only local report · schema ")
	builder.WriteString(fmt.Sprintf("%d</p></main></body></html>\n", ReportSchemaVersion))
	return []byte(builder.String()), nil
}

func targetTransportWarning(target domain.Target) string {
	labels := make([]string, 0, 3)
	if target.Transport.AllowInsecureHTTP {
		labels = append(labels, "Insecure HTTP enabled")
	}
	if target.Transport.AllowInsecureTLS {
		labels = append(labels, "Relaxed TLS verification enabled")
	}
	if warning := strings.TrimSpace(target.Configuration["transportWarning"]); warning != "" {
		labels = append(labels, warning)
	}
	return strings.Join(labels, " · ")
}

func sanitizeStoredSnapshot(redactor security.Redactor, stored StoredSnapshot) StoredSnapshot {
	stored.Snapshot = redactor.SafeSnapshot(stored.Snapshot)
	if stored.CheckerPayloads != nil {
		payloads := make(map[string]any, len(stored.CheckerPayloads))
		for key, payload := range stored.CheckerPayloads {
			payloads[redactor.String(key)] = redactor.Value(payload)
		}
		stored.CheckerPayloads = payloads
	}
	return stored
}

func interruptStoredSnapshot(redactor security.Redactor, stored StoredSnapshot, now time.Time) StoredSnapshot {
	stored = sanitizeStoredSnapshot(redactor, stored)
	results := make(map[string]domain.Result, len(stored.Snapshot.Results))
	for _, result := range stored.Snapshot.Results {
		if result.CompletedAt.IsZero() {
			result = domain.UnknownResult(stored.Snapshot.Run.ID, targetFor(stored.Snapshot.Targets, result.TargetID), "Interrupted before completion", now)
		}
		results[result.TargetID] = result
	}
	for _, target := range stored.Snapshot.Targets {
		if _, ok := results[target.ID]; !ok {
			results[target.ID] = domain.UnknownResult(stored.Snapshot.Run.ID, target, "Interrupted before completion", now)
		}
	}
	ordered := make([]domain.Result, 0, len(results))
	for _, target := range stored.Snapshot.Targets {
		ordered = append(ordered, results[target.ID].Safe())
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].CheckerKey == ordered[j].CheckerKey {
			return ordered[i].TargetID < ordered[j].TargetID
		}
		return ordered[i].CheckerKey < ordered[j].CheckerKey
	})
	statuses := make([]domain.HealthStatus, 0, len(ordered))
	for _, result := range ordered {
		statuses = append(statuses, result.Status)
	}
	stored.Snapshot.Results = ordered
	stored.Snapshot.Run.State = domain.RunInterrupted
	stored.Snapshot.Run.CompletedAt = now
	stored.Snapshot.Run.OverallStatus = domain.AggregateStatus(statuses...)
	return stored
}

func targetFor(targets []domain.Target, id string) domain.Target {
	for _, target := range targets {
		if target.ID == id {
			return target
		}
	}
	return domain.Target{ID: id}
}

func targetName(targets []domain.Target, id string) string {
	for _, target := range targets {
		if target.ID == id {
			return target.Name
		}
	}
	return id
}

func targetEndpoint(targets []domain.Target, id string) string {
	for _, target := range targets {
		if target.ID == id {
			return target.Endpoint
		}
	}
	return ""
}

func sortStoredSnapshots(stored []StoredSnapshot) {
	sort.SliceStable(stored, func(i, j int) bool {
		left, right := stored[i].Snapshot.Run, stored[j].Snapshot.Run
		if left.StartedAt.Equal(right.StartedAt) {
			return left.ID > right.ID
		}
		return left.StartedAt.After(right.StartedAt)
	})
}

func sanitizeActivity(redactor security.Redactor, event ActivityEvent) ActivityEvent {
	event.ID = redactor.String(event.ID)
	event.Kind = redactor.String(event.Kind)
	event.Title = redactor.String(event.Title)
	event.Detail = redactor.String(event.Detail)
	event.RunID = redactor.String(event.RunID)
	event.TargetID = redactor.String(event.TargetID)
	return event
}

func activityID(event ActivityEvent) string {
	return strings.Join([]string{event.Kind, event.RunID, event.TargetID, event.At.UTC().Format(time.RFC3339Nano)}, ":")
}

// MemoryStore is a deterministic repository fixture and a useful adapter
// contract reference. It enforces completed snapshot immutability exactly as a
// SQLite repository should; production wiring can replace it without changing
// Service or frontend mapping code.
type MemoryStore struct {
	mu         sync.RWMutex
	snapshots  map[string]StoredSnapshot
	activities []ActivityEvent
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{snapshots: make(map[string]StoredSnapshot)}
}

func (m *MemoryStore) SaveSnapshot(_ context.Context, stored StoredSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.snapshots[stored.Snapshot.Run.ID]; ok {
		if existing.Snapshot.Run.State == domain.RunCompleted || existing.Snapshot.Run.State == domain.RunCancelled || existing.Snapshot.Run.State == domain.RunFailed || existing.Snapshot.Run.State == domain.RunInterrupted {
			if equalStored(existing, stored) {
				return nil
			}
			return ErrSnapshotImmutable
		}
	}
	m.snapshots[stored.Snapshot.Run.ID] = copyStored(stored)
	return nil
}

func (m *MemoryStore) GetSnapshot(_ context.Context, runID string) (StoredSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	stored, ok := m.snapshots[runID]
	if !ok {
		return StoredSnapshot{}, ErrSnapshotNotFound
	}
	return copyStored(stored), nil
}

func (m *MemoryStore) ListSnapshots(_ context.Context) ([]StoredSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]StoredSnapshot, 0, len(m.snapshots))
	for _, stored := range m.snapshots {
		result = append(result, copyStored(stored))
	}
	sortStoredSnapshots(result)
	return result, nil
}

func (m *MemoryStore) ReplaceSnapshot(_ context.Context, stored StoredSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.snapshots[stored.Snapshot.Run.ID]
	if !ok {
		return ErrSnapshotNotFound
	}
	if !existing.Snapshot.Run.State.Active() {
		return ErrSnapshotImmutable
	}
	m.snapshots[stored.Snapshot.Run.ID] = copyStored(stored)
	return nil
}

func (m *MemoryStore) DeleteSnapshot(_ context.Context, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.snapshots, runID)
	return nil
}

func (m *MemoryStore) AppendActivity(_ context.Context, event ActivityEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activities = append(m.activities, event)
	return nil
}

func (m *MemoryStore) ListActivity(_ context.Context) ([]ActivityEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]ActivityEvent(nil), m.activities...), nil
}

func equalStored(left, right StoredSnapshot) bool {
	a, _ := json.Marshal(left)
	b, _ := json.Marshal(right)
	return string(a) == string(b)
}

func copyStored(stored StoredSnapshot) StoredSnapshot {
	encoded, err := json.Marshal(stored)
	if err == nil {
		var copied StoredSnapshot
		if json.Unmarshal(encoded, &copied) == nil {
			return copied
		}
	}
	// The fallback preserves the repository contract even for an unsupported
	// test-only value inside a checker payload.
	copy := stored
	copy.Snapshot.Targets = append([]domain.Target(nil), stored.Snapshot.Targets...)
	for i := range copy.Snapshot.Targets {
		copy.Snapshot.Targets[i].Configuration = cloneStringMap(stored.Snapshot.Targets[i].Configuration)
	}
	copy.Snapshot.Results = append([]domain.Result(nil), stored.Snapshot.Results...)
	copy.Snapshot.Run.TargetIDs = append([]string(nil), stored.Snapshot.Run.TargetIDs...)
	copy.CheckerPayloads = cloneAnyMap(stored.CheckerPayloads)
	return copy
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	output := make(map[string]string, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}

func cloneAnyMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		encoded, err := json.Marshal(value)
		if err != nil {
			output[key] = security.Redacted
			continue
		}
		var copied any
		if json.Unmarshal(encoded, &copied) != nil {
			output[key] = security.Redacted
		} else {
			output[key] = copied
		}
	}
	return output
}

const ResultSchemaVersion = domain.ResultSchemaVersion
