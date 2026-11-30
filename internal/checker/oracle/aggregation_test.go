package oracle

import (
	"strings"
	"testing"
	"time"
)

func TestWorstStatusUsesArchitecturePrecedence(t *testing.T) {
	tests := []struct {
		name     string
		statuses []HealthStatus
		want     HealthStatus
	}{
		{name: "empty evidence", statuses: nil, want: StatusUnknown},
		{name: "healthy", statuses: []HealthStatus{StatusOK, StatusOK}, want: StatusOK},
		{name: "unknown beats ok", statuses: []HealthStatus{StatusOK, StatusUnknown}, want: StatusUnknown},
		{name: "warning beats unknown", statuses: []HealthStatus{StatusUnknown, StatusWarning}, want: StatusWarning},
		{name: "critical beats warning", statuses: []HealthStatus{StatusWarning, StatusCritical}, want: StatusCritical},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := WorstStatus(test.statuses...); got != test.want {
				t.Fatalf("WorstStatus(%v) = %s, want %s", test.statuses, got, test.want)
			}
		})
	}
}

func TestThresholdsProduceFindingsWithoutDiscardingMeasurements(t *testing.T) {
	result := Result{Measurements: Measurements{Tablespaces: []TablespaceMeasurement{{Name: "USERS", UsedPercent: 96}}}}
	statuses := evaluateMeasurements(&result, DefaultThresholds())
	if WorstStatus(statuses...) != StatusCritical {
		t.Fatalf("expected critical tablespace status, got %v", statuses)
	}
	if len(result.Measurements.Tablespaces) != 1 || len(result.Findings) != 1 {
		t.Fatalf("threshold evaluation discarded evidence: %+v", result)
	}
	if result.Findings[0].Severity != StatusCritical {
		t.Fatalf("unexpected finding: %+v", result.Findings[0])
	}
}

func TestActiveDatabaseStatusIsHealthy(t *testing.T) {
	result := Result{Measurements: Measurements{Database: &DatabaseMeasurement{
		DatabaseState:  "OPEN",
		DatabaseStatus: "ACTIVE",
		OpenMode:       "READ WRITE",
	}}}
	statuses := evaluateMeasurements(&result, DefaultThresholds())
	if got := WorstStatus(append([]HealthStatus{StatusOK}, statuses...)...); got != StatusOK {
		t.Fatalf("ACTIVE Oracle database should be healthy, got %s (%+v)", got, result.Findings)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("healthy ACTIVE database produced findings: %+v", result.Findings)
	}
}

func TestPDBInventoryDoesNotChangeLegacyOverallStatus(t *testing.T) {
	result := Result{Measurements: Measurements{
		Database: &DatabaseMeasurement{
			DatabaseState:  "OPEN",
			DatabaseStatus: "ACTIVE",
			OpenMode:       "READ WRITE",
		},
		PDBs: []PDBMeasurement{{Name: "APP", OpenMode: "MOUNTED", Restricted: "YES"}},
	}}
	statuses := evaluateMeasurements(&result, DefaultThresholds())
	if got := WorstStatus(append([]HealthStatus{StatusOK}, statuses...)...); got != StatusOK {
		t.Fatalf("PDB inventory must not elevate the legacy overall status, got %s (%+v)", got, result.Findings)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("PDB inventory should remain informational, got findings: %+v", result.Findings)
	}
	if len(result.Measurements.PDBs) != 1 || result.Measurements.PDBs[0].OpenMode != "MOUNTED" {
		t.Fatalf("PDB inventory was discarded: %+v", result.Measurements.PDBs)
	}
}

func TestPasswordPolicyMatchesLegacyChecker(t *testing.T) {
	now := time.Date(2026, 9, 16, 8, 0, 0, 0, time.UTC)
	accounts, err := ParseAccountsAt([]Row{
		{"USERNAME": "SYS", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": now.AddDate(0, 0, 1)},
		{"USERNAME": "APP_SOON", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": now.AddDate(0, 0, 15)},
		{"USERNAME": "APP_EXPIRED", "ACCOUNT_STATUS": "EXPIRED", "EXPIRY_DATE": now.AddDate(0, 0, -1)},
		{"USERNAME": "APP_LOCKED_RECENT", "ACCOUNT_STATUS": "LOCKED", "LOCK_DATE": now.AddDate(0, 0, -30)},
		{"USERNAME": "APP_LOCKED_OLD", "ACCOUNT_STATUS": "EXPIRED & LOCKED", "EXPIRY_DATE": now.AddDate(0, 0, -1), "LOCK_DATE": now.AddDate(0, 0, -31)},
		{"USERNAME": "APP_LOCKED_NO_DATE", "ACCOUNT_STATUS": "EXPIRED & LOCKED"},
		{"USERNAME": "APP_EXPIRED_NO_DATE", "ACCOUNT_STATUS": "EXPIRED"},
	}, now)
	if err != nil {
		t.Fatalf("parse accounts: %v", err)
	}
	if len(accounts) != 6 {
		t.Fatalf("expected SYS to be excluded, got %d accounts: %+v", len(accounts), accounts)
	}

	result := Result{
		StartedAt:    now,
		Measurements: Measurements{Accounts: accounts},
	}
	statuses := evaluateMeasurementsAt(&result, DefaultThresholds(), now)
	if got := WorstStatus(statuses...); got != StatusWarning {
		t.Fatalf("legacy password warnings should produce WARNING, got %s", got)
	}
	if len(result.Findings) != 4 {
		t.Fatalf("expected four legacy password warnings, got %d: %+v", len(result.Findings), result.Findings)
	}
	for _, finding := range result.Findings {
		if finding.Severity != StatusWarning {
			t.Fatalf("password warning unexpectedly escalated: %+v", finding)
		}
	}
	if summary := summarizeWithThresholdsAt(result, DefaultThresholds(), now); !strings.Contains(summary, "Passwords 4 warn") {
		t.Fatalf("summary does not use the legacy password policy: %s", summary)
	}
}

func TestUnavailableMeasurementsAreNotReportedAsZero(t *testing.T) {
	summary := summarizeWithThresholds(Result{}, DefaultThresholds())
	for _, expected := range []string{"TS max unavailable", "Passwords unavailable", "Disk max unavailable"} {
		if !strings.Contains(summary, expected) {
			t.Fatalf("missing measurement is misleading in summary: %s", summary)
		}
	}
}

func TestPasswordPolicyAllowsNoMonitoredAccounts(t *testing.T) {
	accounts, err := ParseAccountsAt([]Row{
		{"USERNAME": "SYS", "ACCOUNT_STATUS": "EXPIRED"},
		{"USERNAME": "SYSTEM", "ACCOUNT_STATUS": "LOCKED"},
	}, time.Date(2026, 9, 16, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("system-only account result should be valid: %v", err)
	}
	if len(accounts) != 0 {
		t.Fatalf("expected all system accounts to be excluded, got %+v", accounts)
	}
}
