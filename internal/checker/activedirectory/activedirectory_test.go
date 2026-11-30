package activedirectory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "activedirectory", name)
	value, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(value)
}

func TestReplicationFixturesNormalizeEvidenceAndAge(t *testing.T) {
	now := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		fixture   string
		failures  int
		age       float64
		available bool
	}{
		{name: "healthy", fixture: "repadmin-healthy.csv", failures: 0, age: 10, available: true},
		{name: "stale", fixture: "repadmin-stale.csv", failures: 0, age: 240, available: true},
		{name: "failed", fixture: "repadmin-failed.csv", failures: 2, age: 20, available: true},
		{name: "malformed", fixture: "repadmin-malformed.csv", available: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			evidence := ParseReplicationOutput(fixture(t, test.fixture), now)
			if evidence.Available != test.available {
				t.Fatalf("available = %v, want %v (%+v)", evidence.Available, test.available, evidence)
			}
			if !test.available {
				return
			}
			if evidence.Failures != test.failures || evidence.Partners != 1 && test.name != "healthy" {
				t.Fatalf("normalized evidence = %+v", evidence)
			}
			if evidence.LargestDeltaMinutes == nil || *evidence.LargestDeltaMinutes != test.age {
				t.Fatalf("age = %v, want %.1f", evidence.LargestDeltaMinutes, test.age)
			}
		})
	}
}

func TestParseDiscoveryFiltersDisabledControllersAndSorts(t *testing.T) {
	result, err := ParseDiscoveryJSON(fixture(t, "discovery-healthy.json"), 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.Domain.DNSName != "example.test" || len(result.Controllers) != 2 {
		t.Fatalf("discovery = %+v", result)
	}
	if result.Controllers[0].Hostname != "dc01.example.test" {
		t.Fatalf("controllers are not deterministic: %+v", result.Controllers)
	}
}

func TestEvaluateStatusUsesThresholdsAndUnknownEvidence(t *testing.T) {
	trueValue, falseValue := true, false
	base := ControllerResult{
		LDAPOK:                &trueValue,
		SMBOK:                 &trueValue,
		SYSVOLOK:              &trueValue,
		NETLOGONOK:            &trueValue,
		ReplicationFailures:   intPtr(0),
		ReplicationAgeMinutes: floatPtr(10),
	}
	config := DefaultConfig()
	if got := EvaluateStatus(base, config); got != StatusOK {
		t.Fatalf("healthy status = %s", got)
	}
	base.ReplicationAgeMinutes = floatPtr(float64(config.WarningReplicationAgeMinutes))
	if got := EvaluateStatus(base, config); got != StatusWarning {
		t.Fatalf("warning status = %s", got)
	}
	base.ReplicationAgeMinutes = floatPtr(float64(config.CriticalReplicationAgeMinutes))
	if got := EvaluateStatus(base, config); got != StatusCritical {
		t.Fatalf("critical age status = %s", got)
	}
	base.ReplicationAgeMinutes = nil
	if got := EvaluateStatus(base, config); got != StatusUnknown {
		t.Fatalf("missing age status = %s", got)
	}
	base.ReplicationAgeMinutes = floatPtr(1)
	base.LDAPOK = &falseValue
	if got := EvaluateStatus(base, config); got != StatusCritical {
		t.Fatalf("failed LDAP status = %s", got)
	}
}

func TestAssessControllerKeepsPartialReplicationUnknownAndSafe(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC) }
	config := DefaultConfig()
	config.ServiceNames = []string{"NTDS"}
	probes := Probes{
		TCP: TCPProbeFunc(func(context.Context, string, int) ProbeResult {
			return ProbeResult{Status: StatusOK, Known: true, Reachable: true}
		}),
		Services: ServiceProbeFunc(func(_ context.Context, _ string, service string) ServiceResult {
			return ServiceResult{Name: service, Status: StatusOK, Known: true, Running: true, State: "Running"}
		}),
		Shares: ShareProbeFunc(func(_ context.Context, _ string, share string) ShareResult {
			return ShareResult{Name: share, Status: StatusOK, Known: true, Available: true}
		}),
	}
	result := AssessController(context.Background(), Controller{Hostname: "dc01.example.test", Enabled: true}, config, probes, ReplicationCollectorFunc(func(context.Context, string) (ReplicationEvidence, error) {
		return ReplicationEvidence{Available: false, Diagnostic: "repadmin unavailable"}, nil
	}), clock)
	if result.Status != StatusUnknown || !result.Partial {
		t.Fatalf("partial status = %s partial=%v", result.Status, result.Partial)
	}
	if strings.Contains(result.Summary, "repadmin unavailable") {
		t.Fatal("raw diagnostic leaked into summary")
	}
}

func TestBuildRunResultSanitizesDisplayUnsafeResult(t *testing.T) {
	value := ControllerResult{
		Controller:  Controller{Hostname: "dc01.example.test<script>", Site: "SITE-A"},
		Status:      StatusWarning,
		Summary:     "password=top-secret",
		Replication: ReplicationEvidence{Available: true, Partners: 1, Details: []ReplicationPartner{{SourceDSA: "dc02.example.test", LastSuccessTime: "2026-09-16 09:00:00"}}},
	}
	now := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	run := BuildRunResult(DiscoveryResult{Status: StatusOK}, []ControllerResult{value}, now, now.Add(time.Minute))
	if len(run.Controllers) != 1 || run.Status != StatusWarning {
		t.Fatalf("normalized run = %#v", run)
	}
	if strings.Contains(run.Controllers[0].Summary, "top-secret") || !strings.Contains(run.Controllers[0].Summary, "[REDACTED]") {
		t.Fatalf("secret was not redacted from normalized result: %#v", run.Controllers[0])
	}
}

func TestDomainResultCarriesControllerEvidenceForSystemsRows(t *testing.T) {
	failures := 0
	age := 12.5
	controller := ControllerResult{
		Controller: Controller{Hostname: "dc01.example.test", IPAddress: "10.0.0.2", Site: "HQ", IsGlobalCatalog: true, Enabled: true, OperatingSystem: "Windows Server", OperatingSystemVersion: "10.0", ComputerObjectDN: "CN=DC01,OU=Domain Controllers,DC=example,DC=test"},
		Status:     StatusOK,
		Summary:    "Controller healthy",
		LDAP:       ProbeResult{Status: StatusOK, Known: true},
		SMB:        ProbeResult{Status: StatusOK, Known: true},
		Shares: map[string]ShareResult{
			"SYSVOL":   {Status: StatusOK, Known: true},
			"NETLOGON": {Status: StatusOK, Known: true},
		},
		Replication:           ReplicationEvidence{Available: true, Failures: failures, Partners: 2, LargestDeltaMinutes: &age},
		ReplicationFailures:   &failures,
		ReplicationAgeMinutes: &age,
		ReplicationPartners:   2,
	}
	run := RunResult{Status: StatusOK, Summary: "Collected", Controllers: []ControllerResult{controller}}
	result := toDomainResult(domain.RunRequest{RunID: "run-ad", Target: domain.Target{ID: "target-ad", CheckerKey: domain.CheckerActiveDirectory}}, run)
	if len(result.Findings) != 1 || result.Findings[0].Context == nil {
		t.Fatalf("controller finding context missing: %#v", result.Findings)
	}
	actual, ok := result.Findings[0].Context.Actual.(map[string]any)
	if !ok {
		t.Fatalf("controller context actual type = %T", result.Findings[0].Context.Actual)
	}
	for key, want := range map[string]any{
		"controller":             "dc01.example.test",
		"address":                "10.0.0.2",
		"site":                   "HQ",
		"globalCatalog":          true,
		"enabled":                true,
		"operatingSystem":        "Windows Server",
		"operatingSystemVersion": "10.0",
		"computerObjectDN":       "CN=DC01,OU=Domain Controllers,DC=example,DC=test",
		"ldap":                   string(StatusOK),
		"smb":                    string(StatusOK),
		"sysvol":                 string(StatusOK),
		"netlogon":               string(StatusOK),
		"replicationFailures":    0,
		"replicationAgeMinutes":  12.5,
		"replicationPartners":    2,
	} {
		if actual[key] != want {
			t.Errorf("controller context %q = %#v, want %#v", key, actual[key], want)
		}
	}
}

func intPtr(value int) *int           { return &value }
func floatPtr(value float64) *float64 { return &value }
