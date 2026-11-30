package checkerbridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/checker/activedirectory"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/processutil"
)

func remoteADTarget() domain.Target {
	return domain.Target{ID: "remote-ad", Name: "Remote AD", CheckerKey: domain.CheckerActiveDirectory, Endpoint: "example.test", CredentialProfileID: "ui-profile-id", Configuration: map[string]string{"authenticationMode": "credential", "domain": "example.test", "controller": "dc01.example.test"}}
}

func TestADBridgeUsesCredentialProviderForAllReadOnlyProbes(t *testing.T) {
	const password = "synthetic-domain-password"
	provider := credential.NewMemoryProvider()
	provider.Put(context.Background(), "provider-ad", credential.Material{Username: `EXAMPLE\reader`, Password: password})
	discovery, err := os.ReadFile(filepath.Join("..", "..", "testdata", "activedirectory", "discovery-healthy.json"))
	if err != nil {
		t.Fatal(err)
	}
	// An authenticated peer's evidence is still untrusted and must be redacted.
	discovery = []byte(strings.ReplaceAll(string(discovery), "SITE-A", password))
	csv, err := os.ReadFile(filepath.Join("..", "..", "testdata", "activedirectory", "repadmin-healthy.csv"))
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	counts := map[string]int{}
	var mu sync.Mutex
	commands := activedirectory.CommandRunnerFunc(func(_ context.Context, spec activedirectory.CommandSpec) (activedirectory.ProcessResult, error) {
		data, _ := json.Marshal(spec)
		if strings.Contains(string(data), password) || strings.Contains(string(data), `EXAMPLE\\reader`) {
			t.Error("Credential material entered command arguments/environment")
		}
		script := strings.Join(spec.Args, " ")
		key := ""
		output := ""
		switch {
		case strings.Contains(script, "domain_joined"):
			key = "capability"
			if spec.Environment["ADHC_AUTH_MODE"] != "credential" || spec.Environment["ADHC_CONTROLLER"] != "dc01.example.test" {
				t.Error("explicit connection settings were dropped")
			}
			output = `{"domain_joined":false,"domain":"example.test","authentication_mode":"credential","powershell_available":true,"active_directory_module_available":true,"repadmin_available":true,"permission_ready":true}`
		case strings.Contains(script, "Get-ADDomainController"):
			key = "discovery"
			output = string(discovery)
		case strings.Contains(script, "Get-Service"):
			key = "services"
			output = `{"status":"Running"}`
		case strings.Contains(script, "Test-Path"):
			key = "shares"
			output = `{"available":true}`
		case strings.Contains(script, "/showrepl"):
			key = "replication"
			output = string(csv)
		default:
			t.Errorf("Unexpected native operation: %s", spec.Executable)
		}
		mu.Lock()
		counts[key]++
		mu.Unlock()
		return activedirectory.ProcessResult{Stdout: output}, nil
	})
	checker := newActiveDirectoryChecker(provider)
	factoryCalls := 0
	checker.checkerFactory = func(network *processutil.NetworkCredentials) *activedirectory.DomainChecker {
		factoryCalls++
		if network == nil || network.Username != "reader" || network.Domain != "EXAMPLE" || network.Password != password {
			t.Fatal("The selected Credential Profile did not reach the isolated network runner")
		}
		replication := activedirectory.NewRepadminCollector(commands, activedirectory.DefaultConfig())
		replication.Clock = func() time.Time { return fixed }
		return activedirectory.NewDomainChecker(activedirectory.Dependencies{Commands: commands, Clock: func() time.Time { return fixed }, Replication: replication, DNSProbe: func(context.Context, string, string) *activedirectory.DNSHealth {
			return &activedirectory.DNSHealth{Status: activedirectory.StatusOK}
		}, TimeProbe: func(context.Context, string) *activedirectory.TimeHealth {
			return &activedirectory.TimeHealth{Status: activedirectory.StatusOK}
		}, Probes: activedirectory.Probes{Services: activedirectory.NewPowerShellServiceProber(commands, activedirectory.DefaultConfig()), Shares: activedirectory.NewPowerShellShareProber(commands, activedirectory.DefaultConfig()), TCP: activedirectory.TCPProbeFunc(func(context.Context, string, int) activedirectory.ProbeResult {
			return activedirectory.ProbeResult{Status: activedirectory.StatusOK, Known: true, Reachable: true}
		})}})
	}
	target := remoteADTarget()
	result := checker.Run(context.Background(), domain.RunRequest{RunID: "ad-run", Target: target, CredentialRef: "provider-ad", TimeoutMS: 30000}, nil)
	if result.Status != domain.StatusOK || len(result.Findings) != 2 {
		t.Fatalf("Full remote AD collection failed: status=%s summary=%s findings=%d", result.Status, result.Summary, len(result.Findings))
	}
	for key, want := range map[string]int{"capability": 1, "discovery": 1, "services": 8, "shares": 4, "replication": 2} {
		if counts[key] != want {
			t.Errorf("%s calls=%d, want %d", key, counts[key], want)
		}
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), password) {
		t.Fatal("Credential material leaked into a result")
	}
	material, _ := provider.Get(context.Background(), "provider-ad")
	if connection := checker.TestConnectionWithCredentials(context.Background(), target, material); connection.Status != domain.StatusOK {
		t.Fatalf("Application credential seam failed: %s", connection.Summary)
	}
	// The direct checker seam receives a provider reference rather than a UI ID.
	target.CredentialProfileID = "provider-ad"
	if connection := checker.TestConnection(context.Background(), target); connection.Status != domain.StatusOK {
		t.Fatalf("Provider seam failed: %s", connection.Summary)
	}
	if factoryCalls != 3 {
		t.Fatalf("unexpected checker factory count %d", factoryCalls)
	}
}

func TestADCredentialModeFailsClosedWithoutUsableCredential(t *testing.T) {
	for _, material := range []credential.Material{{}, {Username: `EXAMPLE\reader`, Token: "token-only"}, {Username: `.\local`, Password: "synthetic"}} {
		provider := credential.NewMemoryProvider()
		provider.Put(context.Background(), "provider-ad", material)
		checker := newActiveDirectoryChecker(provider)
		checker.checkerFactory = func(*processutil.NetworkCredentials) *activedirectory.DomainChecker {
			t.Fatal("Invalid credential must not start a native command")
			return nil
		}
		target := remoteADTarget()
		result := checker.Run(context.Background(), domain.RunRequest{Target: target, CredentialRef: "provider-ad"}, nil)
		if result.Status != domain.StatusUnknown || len(result.Findings) == 0 {
			t.Fatal("Missing credentials must produce UNKNOWN")
		}
	}
}

func TestADCurrentIdentityModeRemainsCompatible(t *testing.T) {
	checker := newActiveDirectoryChecker(nil)
	selected := false
	checker.checkerFactory = func(network *processutil.NetworkCredentials) *activedirectory.DomainChecker {
		if network != nil {
			t.Fatal("Current identity must not use the selected profile")
		}
		selected = true
		return activedirectory.NewDomainChecker(activedirectory.Dependencies{Commands: activedirectory.CommandRunnerFunc(func(context.Context, activedirectory.CommandSpec) (activedirectory.ProcessResult, error) {
			return activedirectory.ProcessResult{Stdout: `{"domain_joined":true,"powershell_available":true,"active_directory_module_available":true,"permission_ready":true}`}, nil
		})})
	}
	target := remoteADTarget()
	delete(target.Configuration, "authenticationMode")
	if connection := checker.TestConnection(context.Background(), target); connection.Status != domain.StatusOK || !selected {
		t.Fatalf("Existing AD Target stopped working: %s", connection.Summary)
	}
}
