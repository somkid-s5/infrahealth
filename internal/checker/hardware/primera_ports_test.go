package hardware

import (
	"context"
	"testing"
	"time"
)

type primeraPortsFixture struct{ body string }

func (p primeraPortsFixture) GetPrimera(context.Context, PrimeraEndpoint, int) (HTTPResponse, error) {
	return response([]byte(p.body)), nil
}

func TestPrimeraPortCollectionDoesNotAddSyntheticPort(t *testing.T) {
	p := primeraPortsFixture{body: `{"total":2,"members":[{"portPos":{"node":0,"slot":1,"cardPort":0},"linkState":4},{"portPos":{"node":0,"slot":1,"cardPort":1},"linkState":4}]}`}
	a := NewPrimeraAdapter(validTarget(PlatformPrimera, ProtocolREST), p, nil)
	r := HardwareResult{Coverage: requiredCoverage(PlatformPrimera, ProtocolREST)}
	a.collectPrimeraMembers(context.Background(), PrimeraPortsEndpoint, Limits{}.normalized(), "ports", ComponentPort, &r)
	if len(r.Components) != 2 {
		t.Fatalf("got %d components, want two real ports: %+v", len(r.Components), r.Components)
	}
	for _, c := range r.Coverage {
		if c.ID == "ports" && c.Status != StatusOK {
			t.Fatal("complete port collection marked incomplete")
		}
	}
	p.body = `{"total":3,"members":[{"portPos":{"node":0,"slot":1,"cardPort":0},"linkState":4}]}`
	a.Port = p
	r = HardwareResult{Coverage: requiredCoverage(PlatformPrimera, ProtocolREST)}
	a.collectPrimeraMembers(context.Background(), PrimeraPortsEndpoint, Limits{}.normalized(), "ports", ComponentPort, &r)
	if !r.Partial {
		t.Fatal("member count mismatch was not reported")
	}
}

func TestPrimeraPortLinkStateAndPhysicalIdentity(t *testing.T) {
	for _, tc := range []struct {
		state  string
		unused bool
		want   HealthStatus
	}{{"4", false, StatusOK}, {"5", false, StatusOK}, {"10", false, StatusOK}, {"10", true, StatusOK}, {"6", true, StatusCritical}, {"99", false, StatusUnknown}} {
		body := []byte(`{"total":1,"members":[{"portPos":{"node":0,"slot":1,"cardPort":2},"linkState":` + tc.state + `}]}`)
		cs, err := parseLegacyPrimeraMembers(body, Limits{}, "ports", ComponentPort)
		if err != nil || len(cs) != 1 {
			t.Fatalf("parse failed: %v", err)
		}
		r := HardwareResult{Components: cs}
		if tc.unused {
			r.unusedPortIDs = []string{"ports/0:1:2"}
		}
		r.finalize(time.Time{})
		if r.Status != tc.want || cs[0].Name != "Port 0:1:2" {
			t.Errorf("state=%s unused=%v got=%s component=%+v", tc.state, tc.unused, r.Status, cs[0])
		}
	}
}

func TestPrimeraPortWithoutIdentityIsUnknown(t *testing.T) {
	cs, err := parseLegacyPrimeraMembers([]byte(`{"total":1,"members":[{"linkState":4}]}`), Limits{}, "ports", ComponentPort)
	if err != nil || len(cs) != 1 || cs[0].Status != StatusUnknown {
		t.Fatalf("missing identity: %v %v", cs, err)
	}
}

func TestPrimeraPortInvalidPositionAndDegradedEvidence(t *testing.T) {
	for _, tc := range []struct {
		body string
		want HealthStatus
	}{
		{`{"total":1,"members":[{"portPos":{"node":"bad","slot":1,"cardPort":2},"linkState":4}]}`, StatusUnknown},
		{`{"total":1,"members":[{"portPos":{"node":0,"slot":1,"cardPort":2},"linkState":4,"degradedStates":["failure"]}]}`, StatusWarning},
	} {
		cs, err := parseLegacyPrimeraMembers([]byte(tc.body), Limits{}, "ports", ComponentPort)
		if err != nil || len(cs) != 1 || cs[0].Status != tc.want {
			t.Errorf("got %v err=%v want %s", cs, err, tc.want)
		}
	}
}
