package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
	"github.com/infrahealth/desktop/internal/security"
)

func (s *Service) GetRun(ctx context.Context, id string) (domain.RunSnapshot, error) {
	return s.store.GetRun(ctx, id)
}

func (s *Service) ListResultDetails(ctx context.Context, refs []domain.ResultRef) ([]domain.Result, error) {
	if len(refs) > 128 {
		return nil, errors.New("too many requested results")
	}
	unique := make([]domain.ResultRef, 0, len(refs))
	seen := make(map[domain.ResultRef]struct{}, len(refs))
	for _, ref := range refs {
		if ref.RunID == "" || ref.TargetID == "" || len(ref.RunID) > 512 || len(ref.TargetID) > 512 {
			return nil, errors.New("invalid run result reference")
		}
		if _, ok := seen[ref]; !ok {
			seen[ref] = struct{}{}
			unique = append(unique, ref)
		}
	}
	store, ok := s.store.(interface {
		ListResultDetails(context.Context, []domain.ResultRef) ([]domain.Result, error)
	})
	if !ok {
		return nil, errors.New("run result details are unavailable")
	}
	results, err := store.ListResultDetails(ctx, unique)
	if err != nil {
		return nil, err
	}
	redactor := security.DefaultRedactor()
	for index := range results {
		results[index] = redactor.SafeResult(results[index])
	}
	return results, nil
}

// ListHistory returns the unified, display-safe history view derived from
// immutable run snapshots. The report package owns filtering and aggregation;
// this application method is the host-facing seam.
func (s *Service) ListHistory(ctx context.Context) ([]report.HistoryRow, error) {
	if s.reports == nil {
		return nil, errors.New("report service is not configured")
	}
	return s.reports.History(ctx, report.HistoryFilter{})
}

// ListIssues derives current issues from the latest completed result for each
// Target. Earlier immutable snapshots are never rewritten.
func (s *Service) ListIssues(ctx context.Context) ([]report.ActiveIssue, error) {
	if s.reports == nil {
		return nil, errors.New("report service is not configured")
	}
	return s.reports.ActiveIssues(ctx)
}

// ListActivity returns sanitized local application events. It is deliberately
// not presented as a remote or operator audit log.
func (s *Service) ListActivity(ctx context.Context) ([]report.ActivityEvent, error) {
	if s.reports == nil {
		return nil, errors.New("report service is not configured")
	}
	return s.reports.Activity(ctx, 0)
}

func (s *Service) RecordActivity(ctx context.Context, event report.ActivityEvent) error {
	if s.reports == nil {
		return errors.New("report service is not configured")
	}
	return s.reports.RecordActivity(ctx, event)
}

func (s *Service) ExportJSON(ctx context.Context, runID string) ([]byte, error) {
	if s.reports == nil {
		return nil, errors.New("report service is not configured")
	}
	return s.reports.ExportJSON(ctx, runID)
}

func (s *Service) ExportHTML(ctx context.Context, runID string) ([]byte, error) {
	if s.reports == nil {
		return nil, errors.New("report service is not configured")
	}
	return s.reports.ExportHTML(ctx, runID)
}

// ExportRun is the single host-facing export method used by the desktop shell.
// Only the two reviewed, local report formats are accepted.
func (s *Service) ExportRun(ctx context.Context, runID, format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		data, err := s.ExportJSON(ctx, runID)
		return string(data), err
	case "html":
		data, err := s.ExportHTML(ctx, runID)
		return string(data), err
	default:
		return "", fmt.Errorf("unsupported export format %q", format)
	}
}

// recordActivity is deliberately best-effort. Activity is a display-safe
// local timeline and must never turn a successfully persisted health result
// into a failed Morning Run.
