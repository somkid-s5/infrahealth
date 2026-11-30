package security

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/infrahealth/desktop/internal/domain"
)

func TestRedactorStringKeepsPatternCoverage(t *testing.T) {
	for _, input := range []string{
		"ordinary inventory payload with no matches",
		"prefix Baſic Zm9vYmFy suffix",
		"BEARER\tmarker; Basic Zm9vYmFy",
		"PASSWORD = \"marker value\"",
		"https://example.test/?token=marker&next=yes",
		"-----BEGIN PRIVATE KEY-----\nmarker\n-----END PRIVATE KEY-----",
	} {
		want := privateKeyPEM.ReplaceAllString(input, Redacted)
		want = querySecret.ReplaceAllString(want, `${1}`+Redacted)
		want = bearerSecret.ReplaceAllString(want, Redacted)
		want = basicSecret.ReplaceAllString(want, Redacted)
		want = assignmentSecret.ReplaceAllString(want, `${1}${2}`+Redacted)
		if got := DefaultRedactor().String(input); got != want {
			t.Fatalf("redacted text differs for an inventory or credential pattern")
		}
	}
}

func TestRedactorRemovesKnownAndStructuredSecrets(t *testing.T) {
	marker := "integration-secret-marker-21"
	redactor := NewRedactor(marker)
	payload := map[string]any{
		"password":   marker,
		"nested":     map[string]any{"access_token": marker, "message": "Bearer " + marker},
		"detail":     "https://example.test/check?token=" + marker,
		"privateKey": "-----BEGIN PRIVATE KEY-----\n" + marker + "\n-----END PRIVATE KEY-----",
	}
	encoded, err := redactor.JSON(payload)
	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}
	if strings.Contains(string(encoded), marker) {
		t.Fatalf("redacted JSON contains secret marker: %s", encoded)
	}
	if !strings.Contains(string(encoded), Redacted) {
		t.Fatalf("redacted JSON has no redaction marker: %s", encoded)
	}
}
func TestSafeSnapshotScrubsConfigurationResultsAndPayloads(t *testing.T) {
	marker := "fixture-password-marker-21"
	redactor := NewRedactor(marker)
	target := domain.Target{ID: "target-1", Name: "Target", CheckerKey: domain.CheckerMemory, Endpoint: "192.0.2.1", Enabled: true, Configuration: map[string]string{"password": marker, "environment": "test"}}
	result := domain.Result{RunID: "run-1", TargetID: target.ID, CheckerKey: target.CheckerKey, Status: domain.StatusWarning, Summary: marker, Evidence: []domain.Evidence{{Label: "diagnostic", Value: marker}}, Measurements: []domain.Measurement{{Name: "payload", Value: map[string]any{"token": marker}}}}
	snapshot := redactor.SafeSnapshot(domain.RunSnapshot{Run: domain.Run{ID: "run-1", State: domain.RunCompleted, OverallStatus: domain.StatusWarning}, Targets: []domain.Target{target}, Results: []domain.Result{result}})
	if ContainsMarker(snapshot, marker) {
		t.Fatalf("snapshot still contains marker: %#v", snapshot)
	}
}

func TestSafeResultRecursivelyScrubsFindingContext(t *testing.T) {
	marker := "nested-context-secret-marker"
	redactor := NewRedactor(marker)
	result := domain.Result{Findings: []domain.Finding{{Context: &domain.FindingContext{
		Actual:    map[string]any{"details": []any{map[string]any{"access_token": marker, "message": "Bearer " + marker}}},
		Threshold: []any{map[string]any{"password": marker, "note": marker}},
	}}}}

	safe := redactor.SafeResult(result)
	if ContainsMarker(safe, marker) {
		t.Fatalf("nested finding context still contains marker: %#v", safe.Findings[0].Context)
	}
	if !strings.Contains(fmt.Sprint(safe.Findings[0].Context.Actual), Redacted) || !strings.Contains(fmt.Sprint(safe.Findings[0].Context.Threshold), Redacted) {
		t.Fatalf("nested finding context was not redacted: %#v", safe.Findings[0].Context)
	}
}

func TestProcessArgumentsRejectCredentialFlags(t *testing.T) {
	if err := ValidateProcessArguments([]string{"--worker", "--run-id", "run-1", "--password=fixture-secret"}); err == nil {
		t.Fatal("password process argument unexpectedly allowed")
	}
	if err := ValidateProcessArguments([]string{"--worker", "--run-id", "run-1", "--checker", "server.memory"}); err != nil {
		t.Fatalf("safe process arguments rejected: %v", err)
	}
	if got := DefaultRedactor().Error(errors.New("authorization: Bearer fixture-token")); strings.Contains(got, "fixture-token") {
		t.Fatalf("generic bearer diagnostic leaked token: %s", got)
	}
}
