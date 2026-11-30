package hardware

import (
	"strings"
	"testing"
	"time"
)

func TestHPEPowerMeterHistoricalSamplesDoNotTruncateHealth(t *testing.T) {
	sample := `{"AmbTemp":17,"Average":183,"Cap":0,"CpuAvgFreq":0,"CpuCapLim":100,"CpuMax":0,"CpuPwrSavLim":100,"CpuUtil":2,"CpuWatts":55,"DimmWatts":26,"GpuWatts":0,"Minimum":175,"Peak":265,"PrMode":"dyn","PunCap":false,"Time":"2026-10-28T03:23:11Z","UnachCap":false}`
	body := `{"@odata.type":"#HpePowerMeter.v2_0_1.HpePowerMeter","Name":"PowerMeter","Status":{"Health":"Warning"},"PowerDetail":[` + strings.TrimSuffix(strings.Repeat(sample+",", 288), ",") + `]}`
	d, err := parseGenericDocument([]byte(body), DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/Power/PowerMeter", "HPE", "iLO")
	if err != nil || d.Truncated || len(d.Components) == 0 || d.Components[0].Status != StatusWarning {
		t.Fatalf("historical power samples impacted health: err=%v truncated=%v components=%v", err, d.Truncated, d.Components)
	}
}

func TestHPEPowerHistoryWithUnknownFieldsRemainsIncomplete(t *testing.T) {
	sample := `{"Time":"2026-10-28T03:23:11Z","Status":{"Health":"Critical"}}`
	body := `{"@odata.type":"#HpePowerMeter.v2_0_1.HpePowerMeter","Name":"PowerMeter","PowerDetail":[` + strings.TrimSuffix(strings.Repeat(sample+",", 288), ",") + `]}`
	d, err := parseGenericDocument([]byte(body), DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/Power/PowerMeter", "HPE", "iLO")
	if err != nil || !d.Truncated {
		t.Fatalf("unknown sample fields hidden: err=%v truncated=%v", err, d.Truncated)
	}
}

func TestILOFCIdentityOnlyDoesNotBecomeUnknownHealth(t *testing.T) {
	r, err := ParseRedfish([]byte(`{"Name":"FC adapter","Status":{"Health":"OK"},"FcPorts":[{"PortNumber":1,"WWPN":"10:00:00:00:00:00:00:01"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusOK {
		t.Fatalf("identity-only FC record incorrectly affected health: %s", r.Status)
	}
}

func TestILOFCIdentityWithHealthWarningIsNotIgnored(t *testing.T) {
	r, err := ParseRedfish([]byte(`{"Name":"FC adapter","Status":{"Health":"OK"},"FcPorts":[{"PortNumber":1,"WWPN":"10:00:00:00:00:00:00:01","Status":{"Health":"Warning"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusWarning {
		t.Fatalf("FC health warning was lost: %s", r.Status)
	}
}

func TestRedfishCollectionBudgetAllowsMultipleRequests(t *testing.T) {
	target := validTarget(PlatformHPEiLO, ProtocolRedfish)
	target.Timeout = 20 * time.Second
	if got := redfishCollectionBudget(target.limits().Timeout); got < 60*time.Second {
		t.Fatalf("collection budget %s cuts a multi-resource check short", got)
	}
}

func TestXCCInventoryHasLargerBoundedDefault(t *testing.T) {
	target := validTarget(PlatformLenovoXCC, ProtocolRedfish)
	target.MaxItems = 0
	if target.limits().MaxItems != 512 || redfishTargetBudget(target.Platform, 20*time.Second) != 180*time.Second {
		t.Fatal("XCC inventory budget does not cover expected sensors")
	}
	target.MaxItems = 40
	if target.limits().MaxItems != 40 {
		t.Fatal("explicit item limit was ignored")
	}
}

func TestILONetworkPortShortLinkStates(t *testing.T) {
	for _, tc := range []struct {
		link string
		want HealthStatus
	}{{"Up", StatusUnknown}, {"Down", StatusUnknown}} {
		r, err := ParseRedfish([]byte(`{"Name":"Network adapter port","LinkStatus":"` + tc.link + `"}`))
		if err != nil || r.Status != tc.want {
			t.Errorf("link %s: status=%s err=%v", tc.link, r.Status, err)
		}
	}
}
