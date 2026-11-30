package hardware

import (
	"context"
	"testing"
)

func TestONTAPNodeOperationStatesAreNotHardwareFailures(t *testing.T) {
	body := []byte(`{"num_records":2,"records":[{"uuid":"node-a","name":"node-a","state":"up","ha":{"giveback":{"state":"nothing_to_giveback","status":[{"state":"nothing_to_giveback"}]},"takeover":{"state":"not_attempted"},"interconnect":{"state":"up"},"ports":[{"state":"active"}]}},{"uuid":"node-b","name":"node-b","state":"up","ha":{"takeover":{"state":"not_attempted"}}}]}`)
	s, err := parseLegacyONTAPStatuses(body, Limits{})
	if err != nil || WorstStatus(s...) != StatusOK {
		t.Fatalf("normal HA operation states: %v err=%v", s, err)
	}
}

type ontapFixturePort struct{ body []byte }

func (p ontapFixturePort) GetONTAP(context.Context, ONTAPEndpoint, int) (HTTPResponse, error) {
	return response(p.body), nil
}

func TestONTAPRecordsAreShownAsIndividualNodes(t *testing.T) {
	p := ontapFixturePort{body: []byte(`{"num_records":2,"records":[{"uuid":"a","name":"node-a","state":"up"},{"uuid":"b","name":"node-b","state":"up"}]}`)}
	a := NewONTAPAdapter(validTarget(PlatformONTAP, ProtocolREST), p)
	r := HardwareResult{Coverage: requiredCoverage(PlatformONTAP, ProtocolREST)}
	_, _, _, err := a.collectEndpoint(context.Background(), ONTAPNodesEndpoint, Limits{}.normalized(), &r)
	if err != nil || len(r.Components) != 2 || r.Components[0].Name != "node-a" || r.Components[1].Name != "node-b" {
		t.Fatalf("node components=%+v err=%v", r.Components, err)
	}
}

func TestONTAPPresentDiskWithReportedErrorIsNotOK(t *testing.T) {
	p := ontapFixturePort{body: []byte(`{"num_records":1,"records":[{"name":"disk-a","state":"present","error":[{"type":"failure"}]}]}`)}
	a := NewONTAPAdapter(validTarget(PlatformONTAP, ProtocolREST), p)
	r := HardwareResult{Coverage: requiredCoverage(PlatformONTAP, ProtocolREST)}
	a.collectEndpoint(context.Background(), ONTAPDisksEndpoint, Limits{}.normalized(), &r)
	if len(r.Components) != 1 || r.Components[0].Status != StatusCritical {
		t.Fatalf("reported disk fault lost: %+v", r.Components)
	}
}
