package hardware

import (
	"context"
	"testing"
)

type threePARHealthFixture struct {
	output string
	err    error
}

func (f threePARHealthFixture) Fingerprint(context.Context) (string, error) { return "", nil }
func (f threePARHealthFixture) RunFabricCommand(_ context.Context, c FabricSSHCommand) (string, error) {
	if c != CommandThreePARHealth {
		return "", ErrUnsupported
	}
	return f.output, f.err
}

func TestThreePARCheckhealthSummary(t *testing.T) {
	output := "Checking alert\nChecking cage\nComponent --------Summary Description-------- Qty\nAlert     New alerts                            4\nFile      Filesystems which are over 90% full   1\nPort      Missing SFPs                          1\n-------------------------------------------------\n        3 total                                 6\n"
	findings, err := parseThreePARCheckhealth(output)
	if err != nil || len(findings) != 3 {
		t.Fatalf("findings=%+v err=%v", findings, err)
	}
	for _, f := range findings {
		if f.Severity != StatusWarning {
			t.Fatalf("unexpected severity: %+v", f)
		}
	}
}

func TestThreePARCheckhealthRejectsIncompleteOutput(t *testing.T) {
	if _, err := parseThreePARCheckhealth("Checking node\n"); err == nil {
		t.Fatal("incomplete output accepted")
	}
	if _, err := parseThreePARCheckhealth("Component --Summary Description-- Qty\nPort Missing SFPs 1\n2 total 1\n"); err == nil {
		t.Fatal("inconsistent total accepted")
	}
}

func TestThreePARAdapterUsesPinnedHealthReport(t *testing.T) {
	p := &scriptedPrimeraPort{responses: map[PrimeraEndpoint]HTTPResponse{
		PrimeraSystemEndpoint: response([]byte(`{"totalNodes":2,"onlineNodes":[0,1],"clusterNodes":[0,1],"failedCapacityMiB":0}`)),
		PrimeraDisksEndpoint:  response([]byte(`{"members":[],"total":0}`)), PrimeraCPGsEndpoint: response([]byte(`{"members":[],"total":0}`)), PrimeraPortsEndpoint: response([]byte(`{"members":[],"total":0}`)), PrimeraVolumesEndpoint: response([]byte(`{"members":[],"total":0}`)),
	}}
	a := NewPrimeraAdapter(validTarget(PlatformThreePAR, ProtocolREST), p, nil)
	a.HealthSSH = threePARHealthFixture{output: "Component --Summary Description-- Qty\nPort Missing SFPs 1\n1 total 1\n"}
	r := a.Check(context.Background())
	if r.Status != StatusWarning || r.Partial || r.DeviceHealth == nil || r.DeviceHealth.Source != "ssh:checkhealth" {
		t.Fatalf("status=%s partial=%v findings=%+v", r.Status, r.Partial, r.Findings)
	}
	a.HealthSSH = threePARHealthFixture{output: "Component --Summary Description-- Qty\n0 total 0\n"}
	p.responses[PrimeraDisksEndpoint] = response([]byte(`{"members":[{"id":1,"state":4}],"total":1}`))
	r = a.Check(context.Background())
	if r.Status != StatusOK || r.DeviceHealth == nil {
		t.Fatalf("checkhealth should decide the overall verdict: %+v", r)
	}
	p.responses[PrimeraDisksEndpoint] = response([]byte(`{"members":[],"total":0}`))
	a.HealthSSH = threePARHealthFixture{err: ErrTimeout}
	r = a.Check(context.Background())
	if r.Status != StatusUnknown || !r.Partial {
		t.Fatalf("failed check must remain unknown: %s partial=%v", r.Status, r.Partial)
	}
	if !hasThreePARFinding(r, "threepar-checkhealth-unavailable") {
		t.Fatal("missing checkhealth failure explanation")
	}
	a.HealthSSH = nil
	r = a.Check(context.Background())
	if !hasThreePARFinding(r, "threepar-checkhealth-fingerprint-unconfirmed") {
		t.Fatal("missing fingerprint confirmation explanation")
	}
}

func hasThreePARFinding(r HardwareResult, code string) bool {
	for _, finding := range r.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}
