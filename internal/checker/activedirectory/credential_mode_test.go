package activedirectory

import (
	"context"
	"strings"
	"testing"

	"github.com/infrahealth/desktop/internal/domain"
)

func TestCredentialModeReadyWithoutDomainJoin(t *testing.T) {
	capabilities, err := ParseCapabilityJSON(`{"domain_joined":false,"domain":"example.test","authentication_mode":"credential","powershell_available":true,"active_directory_module_available":true,"repadmin_available":true,"permission_ready":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if !capabilities.ReadyForDiscovery() {
		t.Fatal("Authenticated remote AD account is rejected because the workstation is not domain joined")
	}
	for _, item := range capabilities.Diagnostics {
		if item.Code == "not_domain_joined" {
			t.Fatal("Credential mode must not report domain membership as a failure")
		}
	}
	denied, err := ParseCapabilityJSON(`{"domain_joined":false,"authentication_mode":"credential","powershell_available":true,"active_directory_module_available":true,"permission_ready":false}`)
	if err != nil || denied.ReadyForDiscovery() {
		t.Fatal("Remote authentication must actually succeed")
	}
	current, _ := ParseCapabilityJSON(`{"domain_joined":false,"powershell_available":true,"active_directory_module_available":true,"permission_ready":true}`)
	if current.ReadyForDiscovery() {
		t.Fatal("Current identity mode must retain the existing domain requirement")
	}
}

func TestCredentialModeRequiresExplicitDomainControllerAndProfile(t *testing.T) {
	checker := NewDomainChecker()
	target := domain.Target{ID: "ad", Name: "AD", CheckerKey: domain.CheckerActiveDirectory, Endpoint: "example.test", Configuration: map[string]string{"authenticationMode": "credential"}}
	errors := checker.Validate(target)
	fields := map[string]bool{}
	for _, item := range errors {
		fields[item.Field] = true
	}
	if !fields["configuration.domain"] || !fields["configuration.controller"] || !fields["credentialProfileID"] {
		t.Fatalf("Credential mode accepted incomplete connection settings: %v", errors)
	}
	target.Configuration["domain"] = "example.test"
	target.Configuration["controller"] = "dc01.example.test"
	target.CredentialProfileID = "profile-ad"
	if validation := checker.Validate(target); len(validation) > 0 {
		t.Fatalf("Valid remote configuration rejected: %v", validation)
	}
}

func TestADConnectionUsesExplicitControllerAndMode(t *testing.T) {
	var calls []CommandSpec
	commands := CommandRunnerFunc(func(_ context.Context, spec CommandSpec) (ProcessResult, error) {
		calls = append(calls, spec)
		return ProcessResult{Stdout: `{"domain_joined":false,"domain":"example.test","authentication_mode":"credential","powershell_available":true,"active_directory_module_available":true,"repadmin_available":true,"permission_ready":true}`}, nil
	})
	checker := NewDomainChecker(Dependencies{Commands: commands})
	result := checker.TestConnection(context.Background(), domain.Target{ID: "ad", Name: "AD", Endpoint: "example.test", CredentialProfileID: "profile", Configuration: map[string]string{"authenticationMode": "credential", "domain": "example.test", "controller": "dc01.example.test"}})
	if len(calls) != 1 || calls[0].Environment["ADHC_CONTROLLER"] != "dc01.example.test" || calls[0].Environment["ADHC_AUTH_MODE"] != "credential" {
		t.Fatalf("Explicit AD connection settings did not reach capability check: %v", calls)
	}
	if result.Status != domain.StatusOK {
		t.Fatalf("Authenticated workstation should connect: %s", result.Summary)
	}
	if !strings.Contains(CapabilityScript, "-Server $server") || !strings.Contains(DiscoveryScript, "-Server $server") {
		t.Fatal("AD commands must query the configured DC")
	}
}
