package hardware

import (
	"testing"
	"time"
)

func TestHealthRollupCannotBeHiddenByOK(t *testing.T) {
	r, err := ParseRedfish([]byte(`{"Name":"Adapter 2","Status":{"Health":"OK","HealthRollup":"Warning"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusWarning {
		t.Fatalf("got %s, want WARNING", r.Status)
	}
}

func TestFindingsAndPartialAffectOverall(t *testing.T) {
	for _, tc := range []struct {
		name     string
		partial  bool
		severity HealthStatus
		want     HealthStatus
	}{
		{"missing coverage", true, "", StatusUnknown},
		{"warning finding", false, StatusWarning, StatusWarning},
		{"critical with missing coverage", true, StatusCritical, StatusCritical},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := HardwareResult{Components: []ComponentHealth{{ID: "system", Status: StatusOK}}, Partial: tc.partial}
			if tc.severity != "" {
				r.addFinding(Finding{Code: "test", Severity: tc.severity})
			}
			r.finalizeKnownHealth(time.Time{})
			if r.Status != tc.want {
				t.Fatalf("got %s, want %s", r.Status, tc.want)
			}
		})
	}
}

func TestSameDeviceUnknownCannotBeOverwrittenByOK(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		r := HardwareResult{}
		unknown := ComponentHealth{ID: "port", Kind: ComponentPort, Status: StatusUnknown, Supported: true}
		ok := ComponentHealth{ID: "port", Kind: ComponentPort, Status: StatusOK, Supported: true}
		if reverse {
			r.addComponent(ok)
			r.addComponent(unknown)
		} else {
			r.addComponent(unknown)
			r.addComponent(ok)
		}
		r.finalize(time.Time{})
		if r.Status != StatusUnknown {
			t.Fatalf("unknown hidden by OK, reverse=%v status=%s", reverse, r.Status)
		}
	}
}

func TestFindingsFromDifferentSourcesAreNotDiscarded(t *testing.T) {
	r := HardwareResult{}
	r.addFinding(Finding{Code: "unreadable", Summary: "cannot read", Source: "/one"})
	r.addFinding(Finding{Code: "unreadable", Summary: "cannot read", Source: "/two"})
	if len(r.Findings) != 2 {
		t.Fatalf("distinct incomplete sources collapsed: %+v", r.Findings)
	}
}

func TestEveryPlatformRequiresHealthCoverage(t *testing.T) {
	for _, platform := range []Platform{PlatformRedfish, PlatformHPEiLO, PlatformLenovoXCC, PlatformONTAP, PlatformLenovoDE, PlatformLenovoThinkSystem, PlatformPrimera, PlatformThreePAR, PlatformOracleILOM, PlatformFabricOS} {
		t.Run(string(platform), func(t *testing.T) {
			protocols := []Protocol{ProtocolREST}
			if platform == PlatformFabricOS {
				protocols = append(protocols, ProtocolSSH)
			}
			for _, protocol := range protocols {
				r := newResult(validTarget(platform, protocol), time.Time{}, "fixture", protocol)
				r.addComponent(ComponentHealth{ID: "reachable", Status: StatusOK, Supported: true})
				r.finalize(time.Time{})
				if r.Status != StatusUnknown || len(r.Coverage) == 0 {
					t.Fatalf("%s %s allowed unverified health: %s", platform, protocol, r.Status)
				}
				r = newResult(validTarget(platform, protocol), time.Time{}, "fixture", protocol)
				for _, check := range r.Coverage {
					r.cover(check.ID, true, "fixture")
				}
				r.addComponent(ComponentHealth{ID: "health", Status: StatusOK, Supported: true})
				r.finalize(time.Time{})
				if r.Status != StatusOK {
					t.Fatalf("complete %s %s: %s", platform, protocol, r.Status)
				}
			}
		})
	}
}

func TestKnownCriticalSurvivesCollectionFailure(t *testing.T) {
	r := HardwareResult{Components: []ComponentHealth{{ID: "disk", Status: StatusCritical}}}
	r.fail(FailureAuthentication, "auth", "Cannot read another resource", false)
	r.finalize(time.Time{})
	if r.Status != StatusCritical {
		t.Fatalf("known critical hidden: %s", r.Status)
	}
}

func TestUnknownRollupCannotBeHiddenByOK(t *testing.T) {
	r, err := ParseRedfish([]byte(`{"Name":"NIC","Status":{"Health":"OK","HealthRollup":"UnknownVendorState"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusUnknown {
		t.Fatalf("got %s", r.Status)
	}
}

func TestVendorParsersRetainIncompleteOrDegradedMemberHealth(t *testing.T) {
	ontap, err := ParseONTAP([]byte(`{"records":[{"name":"node-1","state":"up"},{"name":"node-2"}]}`))
	if err != nil || ontap.Status != StatusUnknown {
		t.Fatalf("ONTAP missing node status: %s %v", ontap.Status, err)
	}
	ontap, err = ParseONTAP([]byte(`{"state":"up","healthy":false}`))
	if err != nil || ontap.Status != StatusCritical {
		t.Fatalf("ONTAP unhealthy flag: %s %v", ontap.Status, err)
	}
	ilom, err := ParseOracleILOM([]byte(`{"health":"OK","HealthRollup":"Critical"}`))
	if err != nil || ilom.Status != StatusCritical {
		t.Fatalf("ILOM rollup: %s %v", ilom.Status, err)
	}
	lenovo, err := ParseLenovoDE([]byte(`{"status":"optimal","controllers":[{"id":"A","status":"optimal"},{"id":"B"}]}`))
	if err != nil || lenovo.Status != StatusUnknown {
		t.Fatalf("Lenovo missing controller health: %s %v", lenovo.Status, err)
	}
	lenovo, err = ParseLenovoDE([]byte(`{"status":"optimal","drives":[{"id":"disk-1","status":"failed"}]}`))
	if err != nil || lenovo.Status != StatusCritical {
		t.Fatalf("Lenovo failed drive: %s %v", lenovo.Status, err)
	}
}

func TestFirmwareInventoryCannotProveHealthOrHideKnownFailure(t *testing.T) {
	r := HardwareResult{Components: []ComponentHealth{{Kind: ComponentFirmware, Status: StatusOK, State: "collected"}}}
	r.finalize(time.Time{})
	if r.Status != StatusUnknown {
		t.Fatalf("inventory proved health: %s", r.Status)
	}
	r = HardwareResult{Components: []ComponentHealth{{ID: "system", Status: StatusOK}, {Kind: ComponentFirmware, Status: StatusCritical}}}
	r.finalize(time.Time{})
	if r.Status != StatusCritical {
		t.Fatalf("firmware critical hidden: %s", r.Status)
	}
	r = HardwareResult{Components: []ComponentHealth{{ID: "system", Status: StatusOK}}, Firmware: []FirmwareRecord{{Name: "BIOS", Status: StatusWarning}}}
	r.finalize(time.Time{})
	if r.Status != StatusWarning {
		t.Fatalf("firmware warning hidden: %s", r.Status)
	}
}

func TestFailedOperationalStateAndMissingMemberHealthCannotBeOK(t *testing.T) {
	for _, tc := range []struct {
		body string
		want HealthStatus
	}{
		{`{"Name":"NIC","Status":{"Health":"OK","State":"Failed"}}`, StatusCritical},
		{`{"Name":"Server","Status":{"Health":"OK"},"Memory":[{"Name":"DIMM"}]}`, StatusUnknown},
		{`{"Name":"NIC","Status":{"Health":"OK"},"PhysicalPorts":[{"PortNumber":2}]}`, StatusUnknown},
	} {
		r, err := ParseRedfish([]byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if r.Status != tc.want {
			t.Fatalf("got %s want %s", r.Status, tc.want)
		}
	}
}
