package policy

import (
	"errors"
	"testing"
)

func TestHTTPPolicyAllowsReadsAndOnlyReviewedAuthentication(t *testing.T) {
	policy := HTTPMethodPolicy{ReviewedAuthentication: []ReviewedAuthenticationEndpoint{{Path: "/session", ReviewID: "auth-v1"}}}
	for _, test := range []struct {
		name string
		request HTTPRequest
		wantErr bool
	}{
		{name: "get", request: HTTPRequest{Method: "GET", Path: "/health", EndpointKind: HTTPReadEndpoint}},
		{name: "head", request: HTTPRequest{Method: "HEAD", Path: "/health", EndpointKind: HTTPReadEndpoint}},
		{name: "reviewed auth", request: HTTPRequest{Method: "POST", Path: "/session", EndpointKind: HTTPAuthenticationEndpoint, ReviewID: "auth-v1"}},
		{name: "unreviewed auth", request: HTTPRequest{Method: "POST", Path: "/session", EndpointKind: HTTPAuthenticationEndpoint, ReviewID: "wrong"}, wantErr: true},
		{name: "read post", request: HTTPRequest{Method: "POST", Path: "/health", EndpointKind: HTTPReadEndpoint}, wantErr: true},
		{name: "delete", request: HTTPRequest{Method: "DELETE", Path: "/health", EndpointKind: HTTPReadEndpoint}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := policy.Authorize(test.request)
			if (err != nil) != test.wantErr {
				t.Fatalf("Authorize() error = %v, wantErr %v", err, test.wantErr)
			}
			if test.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("error = %v, want ErrForbidden", err)
			}
		})
	}
	if policy.HasGlobalVerificationBypass() {
		t.Fatal("HTTP policy exposes a global verification bypass")
	}
}
func TestSelectCatalogRejectsWriteAndInjectionStatements(t *testing.T) {
	if _, err := NewQueryCatalog(map[string]string{"safe": "SELECT status FROM v$instance"}); err != nil {
		t.Fatalf("safe catalog rejected: %v", err)
	}
	for _, statement := range []string{
		"UPDATE targets SET status = 'OK'",
		"SELECT 1; DELETE FROM targets",
		"SELECT status FROM targets FOR UPDATE",
		"SELECT status FROM targets -- hide a write",
		"BEGIN dangerous_procedure; END",
	} {
		if err := ValidateSelectOnly(statement); err == nil {
			t.Errorf("ValidateSelectOnly(%q) unexpectedly allowed", statement)
		}
	}
	if err := ValidateSelectOnly("SELECT 'UPDATE is text' FROM dual"); err != nil {
		t.Fatalf("quoted text rejected: %v", err)
	}
}

func TestNamedSSHAndSFTPOperationsFailClosed(t *testing.T) {
	catalog := DefaultSSHCommandCatalog()
	if _, err := catalog.Resolve(SSHMemorySummary); err != nil {
		t.Fatalf("named SSH command rejected: %v", err)
	}
	if err := ValidateRawSSHCommand("rm -rf /var/lib/app"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("raw SSH command error = %v, want ErrForbidden", err)
	}
	for _, operation := range []SFTPOperation{"write", "remove", "rename"} {
		if err := AuthorizeSFTP(operation); !errors.Is(err, ErrForbidden) {
			t.Errorf("SFTP operation %q error = %v, want ErrForbidden", operation, err)
		}
	}
	for _, operation := range []SFTPOperation{SFTPList, SFTPStat, SFTPRead} {
		if err := AuthorizeSFTP(operation); err != nil {
			t.Errorf("read-only SFTP operation %q rejected: %v", operation, err)
		}
	}
}

func TestPowerShellIsEmbeddedAndNonInterpolated(t *testing.T) {
	if _, err := EmbeddedPowerShell(PowerShellMemoryCIM); err != nil {
		t.Fatalf("embedded read script rejected: %v", err)
	}
	for _, script := range []string{
		"Invoke-Expression $userInput",
		"Get-CimInstance Win32_OperatingSystem | Out-File result.txt",
		"Get-CimInstance $(Get-Command evil)",
	} {
		if err := ValidatePowerShellScript(script); err == nil {
			t.Errorf("ValidatePowerShellScript(%q) unexpectedly allowed", script)
		}
	}
}

func TestTargetTransportExceptionRequiresVisibleRiskMarker(t *testing.T) {
	if err := ValidateTargetTransport(TargetTransportPolicy{TargetID: "target-1", AllowInsecureHTTP: true}); err == nil {
		t.Fatal("unmarked insecure HTTP exception unexpectedly allowed")
	}
	if err := ValidateTargetTransport(TargetTransportPolicy{TargetID: "target-1", VerifyTLS: true, AllowInsecureHTTP: true, Warning: "Legacy endpoint; review before use"}); err != nil {
		t.Fatalf("marked exception rejected: %v", err)
	}
}
