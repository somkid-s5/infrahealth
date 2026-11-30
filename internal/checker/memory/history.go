package memory

import (
	"sort"
	"time"
)

type HistoryRow struct {
	ID          string    `json:"id"`
	Scope       string    `json:"scope"`
	Status      Status    `json:"status"`
	CompletedAt time.Time `json:"completed_at"`
	ResultCount int       `json:"result_count"`
	IssueCount  int       `json:"issue_count"`
	DurationMS  int64     `json:"duration_ms"`
}

type ActiveIssue struct {
	TargetID     string             `json:"target_id"`
	TargetName   string             `json:"target_name"`
	Host         string             `json:"host,omitempty"`
	Status       Status             `json:"status"`
	Summary      string             `json:"summary"`
	Findings     []Finding          `json:"findings,omitempty"`
	Measurements MemoryMeasurements `json:"measurements"`
	RunID        string             `json:"run_id,omitempty"`
	CompletedAt  time.Time          `json:"completed_at"`
}

func normalizedSnapshot(snapshot RunSnapshot, secrets ...string) RunSnapshot {
	if snapshot.SchemaVersion == 0 {
		snapshot.SchemaVersion = ResultSchemaVersion
	}
	if snapshot.Checker == "" {
		snapshot.Checker = CheckerKey
	}
	for index := range snapshot.Results {
		snapshot.Results[index] = sanitizeResultWithSecrets(snapshot.Results[index], secrets...)
		if snapshot.Results[index].RunID == "" {
			snapshot.Results[index].RunID = snapshot.ID
		}
	}
	if !snapshot.Status.Valid() {
		snapshot.Status = AggregateStatus(snapshot.Results)
	}
	return snapshot
}

func completedAt(snapshot RunSnapshot) time.Time {
	if !snapshot.CompletedAt.IsZero() {
		return snapshot.CompletedAt
	}
	return snapshot.StartedAt
}

func HistoryRows(snapshots []RunSnapshot) []HistoryRow {
	ordered := append([]RunSnapshot(nil), snapshots...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := completedAt(ordered[i]), completedAt(ordered[j])
		if left.Equal(right) {
			return ordered[i].ID > ordered[j].ID
		}
		return left.After(right)
	})
	rows := make([]HistoryRow, 0, len(ordered))
	for _, snapshot := range ordered {
		snapshot = normalizedSnapshot(snapshot)
		issues := 0
		for _, result := range snapshot.Results {
			if NormalizeStatus(string(result.Status)) != StatusOK {
				issues++
			}
		}
		rows = append(rows, HistoryRow{
			ID:          snapshot.ID,
			Scope:       snapshot.Scope,
			Status:      snapshot.Status,
			CompletedAt: completedAt(snapshot),
			ResultCount: len(snapshot.Results),
			IssueCount:  issues,
			DurationMS:  snapshot.DurationMS,
		})
	}
	return rows
}

// ActiveIssues returns the latest result for each Target, then filters to the
// actionable statuses. There is intentionally no acknowledgement state.
func ActiveIssues(snapshots []RunSnapshot) []ActiveIssue {
	ordered := append([]RunSnapshot(nil), snapshots...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := completedAt(ordered[i]), completedAt(ordered[j])
		if left.Equal(right) {
			return ordered[i].ID < ordered[j].ID
		}
		return left.Before(right)
	})
	latest := make(map[string]ActiveIssue)
	for _, snapshot := range ordered {
		for _, result := range snapshot.Results {
			result = sanitizeResult(result)
			key := result.TargetID
			if key == "" {
				key = result.TargetName + "\x00" + result.Host
			}
			latest[key] = ActiveIssue{
				TargetID:     result.TargetID,
				TargetName:   result.TargetName,
				Host:         result.Host,
				Status:       NormalizeStatus(string(result.Status)),
				Summary:      result.Summary,
				Findings:     append([]Finding(nil), result.Findings...),
				Measurements: result.Measurements,
				RunID:        result.RunID,
				CompletedAt:  result.CompletedAt,
			}
		}
	}
	issues := make([]ActiveIssue, 0, len(latest))
	for _, issue := range latest {
		if issue.Status == StatusWarning || issue.Status == StatusCritical || issue.Status == StatusUnknown {
			issues = append(issues, issue)
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if statusRank(issues[i].Status) == statusRank(issues[j].Status) {
			return issues[i].TargetName < issues[j].TargetName
		}
		return statusRank(issues[i].Status) > statusRank(issues[j].Status)
	})
	return issues
}

type RetentionPolicy struct {
	MaxCount int           `json:"max_count"`
	MaxAge   time.Duration `json:"-"`
}

func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{MaxCount: DefaultHistoryLimit, MaxAge: DefaultHistoryAge}
}

// RetainSnapshots only receives in-database snapshots. Exported files are not
// represented by this API and therefore cannot be removed by retention.
func RetainSnapshots(snapshots []RunSnapshot, now time.Time) []RunSnapshot {
	policy := DefaultRetentionPolicy()
	return RetainSnapshotsWithPolicy(snapshots, now, policy)
}

func RetainSnapshotsWithPolicy(snapshots []RunSnapshot, now time.Time, policy RetentionPolicy) []RunSnapshot {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if policy.MaxCount <= 0 {
		policy.MaxCount = DefaultHistoryLimit
	}
	if policy.MaxAge <= 0 {
		policy.MaxAge = DefaultHistoryAge
	}
	ordered := append([]RunSnapshot(nil), snapshots...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := completedAt(ordered[i]), completedAt(ordered[j])
		if left.Equal(right) {
			return ordered[i].ID > ordered[j].ID
		}
		return left.After(right)
	})
	cutoff := now.Add(-policy.MaxAge)
	kept := make([]RunSnapshot, 0, minInt(policy.MaxCount, len(ordered)))
	for _, snapshot := range ordered {
		when := completedAt(snapshot)
		if !when.IsZero() && when.Before(cutoff) {
			continue
		}
		kept = append(kept, snapshot)
		if len(kept) >= policy.MaxCount {
			break
		}
	}
	return kept
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}
