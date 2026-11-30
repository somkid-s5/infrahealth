package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

// ListReportSnapshots provides only the fields used by History and Active Issues.
// Full snapshots remain available through GetRun for reporting and export.
func (s *Store) ListReportSnapshots(ctx context.Context, limit int) ([]report.StoredSnapshot, error) {
	return s.readReportSnapshots(ctx, `
		WITH recent AS (
			SELECT id, scope, state, started_at, completed_at, overall_status FROM runs
			ORDER BY started_at DESC, id DESC LIMIT ?
		)`, limit)
}

func (s *Store) GetRunSummary(ctx context.Context, runID string) (domain.RunSnapshot, error) {
	snapshots, err := s.readReportSnapshots(ctx, `
		WITH recent AS (
			SELECT id, scope, state, started_at, completed_at, overall_status FROM runs WHERE id = ?
		)`, runID)
	if err != nil {
		return domain.RunSnapshot{}, err
	}
	if len(snapshots) == 0 {
		return domain.RunSnapshot{}, ErrNotFound
	}
	return snapshots[0].Snapshot, nil
}

func (s *Store) readReportSnapshots(ctx context.Context, runsQuery string, arg any) ([]report.StoredSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, runsQuery+`
		SELECT r.id, r.scope, r.state, r.started_at, r.completed_at, r.overall_status,
		       s.target_id, s.target_name, s.insecure_http, s.insecure_tls, s.transport_warning, s.result_summary
		FROM recent r LEFT JOIN run_result_summaries s ON s.run_id = r.id
		ORDER BY r.started_at DESC, r.id DESC, s.target_id`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	snapshots := make([]report.StoredSnapshot, 0)
	var current *domain.RunSnapshot
	for rows.Next() {
		var run domain.Run
		var started string
		var completed, targetID, name, warning, resultJSON sql.NullString
		var insecureHTTP, insecureTLS sql.NullBool
		if err := rows.Scan(&run.ID, &run.Scope, &run.State, &started, &completed, &run.OverallStatus,
			&targetID, &name, &insecureHTTP, &insecureTLS, &warning, &resultJSON); err != nil {
			return nil, err
		}
		if current == nil || current.Run.ID != run.ID {
			run.StartedAt, err = parseTimestamp(started)
			if err != nil {
				return nil, err
			}
			if completed.Valid {
				run.CompletedAt, err = parseTimestamp(completed.String)
				if err != nil {
					return nil, err
				}
			}
			snapshots = append(snapshots, report.StoredSnapshot{Snapshot: domain.RunSnapshot{Run: run}})
			current = &snapshots[len(snapshots)-1].Snapshot
		}
		if !targetID.Valid {
			continue
		}
		target := domain.Target{ID: targetID.String, Name: name.String, Transport: domain.TransportPolicy{
			AllowInsecureHTTP: insecureHTTP.Bool, AllowInsecureTLS: insecureTLS.Bool,
		}}
		if warning.String != "" {
			target.Configuration = map[string]string{"transportWarning": warning.String}
		}
		current.Targets = append(current.Targets, target)
		if resultJSON.Valid {
			var result domain.Result
			if err := json.Unmarshal([]byte(resultJSON.String), &result); err != nil {
				return nil, fmt.Errorf("decode run result summary: %w", err)
			}
			current.Results = append(current.Results, result.Safe())
		}
	}
	return snapshots, rows.Err()
}

func (s *Store) ListResultDetails(ctx context.Context, refs []domain.ResultRef) ([]domain.Result, error) {
	if len(refs) == 0 {
		return []domain.Result{}, nil
	}
	encoded, err := json.Marshal(refs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT rt.result_json
		FROM json_each(?) AS requested
		JOIN run_targets rt ON rt.run_id = json_extract(requested.value, '$.runID')
		                   AND rt.target_id = json_extract(requested.value, '$.targetID')
		WHERE rt.result_json IS NOT NULL`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]domain.Result, 0, len(refs))
	for rows.Next() {
		var payload []byte
		var result domain.Result
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &result); err != nil {
			return nil, fmt.Errorf("decode requested run result: %w", err)
		}
		results = append(results, result)
	}
	return results, rows.Err()
}
