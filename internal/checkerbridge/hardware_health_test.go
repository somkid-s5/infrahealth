package checkerbridge

import (
	"context"
	"github.com/infrahealth/desktop/internal/checker/hardware"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDiscoveredRedfishTransportIsReadOnlyAndPropagatesCoverage(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected mutation: %s", r.Method)
		}
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/redfish/v1/":
			w.Write([]byte(`{"RedfishVersion":"1.6","Systems":{"@odata.id":"/redfish/v1/Systems"}}`))
		case "/redfish/v1/Systems":
			w.Write([]byte(`{"Members":[{"@odata.id":"/redfish/v1/Systems/other-ID"}]}`))
		case "/redfish/v1/Systems/other-ID":
			w.Write([]byte(`{"Id":"other-ID","Name":"Server","Status":{"Health":"Critical"},"Memory":{"@odata.id":"/redfish/v1/Systems/other-ID/Memory"}}`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	target := hardware.TargetConfig{ID: "ilo", Name: "iLO", Address: server.URL, Platform: hardware.PlatformRedfish, Protocol: hardware.ProtocolRedfish, HTTP: hardware.HTTPPolicy{AllowInsecureHTTP: true, Warning: "test-only HTTP"}}
	port, diagnostic := newHardwareHTTPPort(target, credential.Material{})
	if diagnostic.present() {
		t.Fatal(diagnostic)
	}
	if _, err := port.GetRedfishResource(context.Background(), "https://other.invalid/redfish/v1/Systems"); err == nil {
		t.Fatal("off-origin accepted")
	}
	result := hardware.NewRedfishAdapter(target, port).Check(context.Background())
	if result.Status != hardware.StatusCritical || !result.Partial {
		t.Fatalf("%s partial %v", result.Status, result.Partial)
	}
	converted := hardwareResult(domain.RunRequest{Target: domain.Target{ID: "ilo"}}, time.Now(), result)
	if converted.Status != domain.StatusCritical || !converted.Partial {
		t.Fatalf("domain result %s", converted.Status)
	}
	found := false
	for _, e := range converted.Evidence {
		if e.Label == "hardware.coverage" {
			found = true
		}
	}
	if !found {
		t.Fatal("coverage lost before persistence/reporting")
	}
	for _, p := range paths {
		if p == "/redfish/v1/Systems/1" {
			t.Fatal("hardcoded ID")
		}
	}
}

func TestHardwareFindingKeepsSourceInDetails(t *testing.T) {
	r := hardware.HardwareResult{Findings: []hardware.Finding{{Code: "unreadable", Severity: hardware.StatusUnknown, Summary: "Cannot read", Source: "/redfish/v1/Systems/A/Memory"}}}
	converted := hardwareResult(domain.RunRequest{}, time.Now(), r)
	if len(converted.Findings) != 1 || converted.Findings[0].Detail != "Source: /redfish/v1/Systems/A/Memory" {
		t.Fatalf("source lost: %+v", converted.Findings)
	}
}

func TestInformationalPortDoesNotBecomeUnknownFinding(t *testing.T) {
	r := hardware.HardwareResult{Status: hardware.StatusOK, Components: []hardware.ComponentHealth{{ID: "port1", Name: "Port 1", Kind: hardware.ComponentPort, Status: hardware.StatusUnknown, Supported: true, LinkStatus: "LinkDown", Informational: true}}}
	converted := hardwareResult(domain.RunRequest{}, time.Now(), r)
	if len(converted.Findings) != 0 {
		t.Fatalf("connectivity created a health finding: %+v", converted.Findings)
	}
	for _, e := range converted.Evidence {
		if e.Label == "component.port1.informational" && e.Value == "true" {
			return
		}
	}
	t.Fatal("informational marker lost")
}
