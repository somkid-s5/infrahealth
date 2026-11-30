package hardware

import (
	"context"
	"testing"
)

func TestILOMCoolingExposesTemperatureAndIndividualFans(t *testing.T) {
	p := &scriptedILOMPort{responses: map[ILOMEndpoint]HTTPResponse{
		ILOMRootEndpoint:       response([]byte(`{"Targets":[]}`)),
		ILOMSystemEndpoint:     response([]byte(`{"health":"OK","Targets":[{"name":"Cooling","uri":"/rest/v1/System/Cooling"}]}`)),
		ILOMProcessorsEndpoint: response([]byte(`{"health":"OK"}`)), ILOMMemoryEndpoint: response([]byte(`{"health":"OK"}`)), ILOMPowerEndpoint: response([]byte(`{"health":"OK"}`)),
		ILOMFansEndpoint:           response([]byte(`{"health":"OK","inlet_temp":21,"exhaust_temp":33,"Targets":[{"name":"Fans","uri":"/rest/v1/System/Cooling/Fans"}]}`)),
		ILOMFansCollectionEndpoint: response([]byte(`{"Collection":[{"Target":"/rest/v1/System/Cooling/Fans/Fan_0","location":"Fan 0","health":"OK"},{"Target":"/rest/v1/System/Cooling/Fans/Fan_1","location":"Fan 1","health":"OK"}]}`)),
		ILOMStorageEndpoint:        response([]byte(`{"health":"OK"}`)),
	}}
	r := NewOracleILOMAdapter(validTarget(PlatformOracleILOM, ProtocolREST), p).Check(context.Background())
	fans := 0
	for _, c := range r.Components {
		if c.Kind == ComponentFan && c.ID != "fans" {
			fans++
		}
	}
	if r.Status != StatusOK || r.Partial || fans != 2 {
		t.Fatalf("cooling inventory: status=%s partial=%v fans=%d findings=%+v", r.Status, r.Partial, fans, r.Findings)
	}
}

func TestILOMCoolingHealthWarningRemainsVisible(t *testing.T) {
	p := &scriptedILOMPort{responses: map[ILOMEndpoint]HTTPResponse{ILOMRootEndpoint: response([]byte(`{}`)), ILOMSystemEndpoint: response([]byte(`{"health":"OK","Targets":[]}`)), ILOMProcessorsEndpoint: response([]byte(`{"health":"OK"}`)), ILOMMemoryEndpoint: response([]byte(`{"health":"OK"}`)), ILOMPowerEndpoint: response([]byte(`{"health":"OK"}`)), ILOMFansEndpoint: response([]byte(`{"health":"Degraded","inlet_temp":21,"exhaust_temp":33}`)), ILOMStorageEndpoint: response([]byte(`{"health":"OK"}`))}}
	r := NewOracleILOMAdapter(validTarget(PlatformOracleILOM, ProtocolREST), p).Check(context.Background())
	if r.Status != StatusOK || !hasComponentStatus(r, "cooling-temperature", StatusWarning) {
		t.Fatalf("overall=%s cooling warning not retained: %+v", r.Status, r.Components)
	}
}
