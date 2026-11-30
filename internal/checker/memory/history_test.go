package memory

import (
	"testing"
	"time"
)

func TestHistoryRowsAndIssuesUseLatestMemoryResult(t *testing.T) {
	base := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)
	target := Target{ID: "linux-1", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux"}
	old := RunSnapshot{ID: "run-old", CompletedAt: base, Results: []Result{{TargetID: target.ID, TargetName: target.Name, Status: StatusCritical, Summary: "old"}}}
	newer := RunSnapshot{ID: "run-new", CompletedAt: base.Add(time.Hour), Results: []Result{{TargetID: target.ID, TargetName: target.Name, Status: StatusOK, Summary: "healthy"}}}
	rows := HistoryRows([]RunSnapshot{old, newer})
	if len(rows) != 2 || rows[0].ID != "run-new" {
		t.Fatalf("history rows = %#v", rows)
	}
	if issues := ActiveIssues([]RunSnapshot{old, newer}); len(issues) != 0 {
		t.Fatalf("issues = %#v, want empty after latest OK", issues)
	}

	unknown := newer
	unknown.ID = "run-unknown"
	unknown.CompletedAt = base.Add(2 * time.Hour)
	unknown.Results = []Result{{TargetID: target.ID, TargetName: target.Name, Status: StatusUnknown, Summary: "cannot collect"}}
	issues := ActiveIssues([]RunSnapshot{old, newer, unknown})
	if len(issues) != 1 || issues[0].Status != StatusUnknown {
		t.Fatalf("unknown issues = %#v", issues)
	}
}

func TestRetentionKeepsNewest500And90DayWindow(t *testing.T) {
	now := time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC)
	runs := make([]RunSnapshot, 0, 503)
	for i := 0; i < 503; i++ {
		runs = append(runs, RunSnapshot{ID: "run-" + string(rune(i)), CompletedAt: now.Add(-time.Duration(i) * time.Hour)})
	}
	runs = append(runs, RunSnapshot{ID: "too-old", CompletedAt: now.Add(-91 * 24 * time.Hour)})
	kept := RetainSnapshots(runs, now)
	if len(kept) != 500 {
		t.Fatalf("kept %d snapshots, want 500", len(kept))
	}
	for _, run := range kept {
		if run.ID == "too-old" {
			t.Fatal("retention kept run older than 90 days")
		}
	}
}
