package hardware

import (
	"strings"
	"testing"
	"time"
)

func TestRedfishPowerSupplyViewsSharePhysicalIdentity(t *testing.T) {
	legacy := []byte(`{"Name":"Power","Status":{"Health":"OK"},"PowerSupplies":[{"@odata.id":"/redfish/v1/Chassis/1/Power#/PowerSupplies/0","Name":"PSU1","SerialNumber":"fixture-serial-1","Location":{"PartLocation":{"LocationOrdinalValue":1}},"Status":{"Health":"OK"}}],"PowerControl":[{"Name":"Server Power Control","Status":{"Health":"OK"}}]}`)
	modern := []byte(`{"@odata.id":"/redfish/v1/Chassis/1/PowerSubsystem/PowerSupplies/PSU1","Name":"Power Supply 1","SerialNumber":"fixture-serial-1","Location":{"PartLocation":{"LocationOrdinalValue":1}},"Status":{"Health":"Warning"}}`)
	a, err := parseGenericDocument(legacy, DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/Power", "Lenovo", "XCC")
	if err != nil {
		t.Fatal(err)
	}
	b, err := parseGenericDocument(modern, DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/PowerSubsystem/PowerSupplies/PSU1", "Lenovo", "XCC")
	if err != nil {
		t.Fatal(err)
	}
	r := HardwareResult{}
	r.mergeDocument(a)
	r.mergeDocument(b)
	r.finalize(time.Time{})
	count := 0
	for _, c := range r.Components {
		if c.Kind == ComponentPower && c.ID != "redfish:/redfish/v1/Chassis/1/Power//Power" {
			count++
		}
	}
	if count != 1 || r.Status != StatusWarning {
		t.Fatalf("power supply count=%d status=%s components=%+v", count, r.Status, r.Components)
	}
	other := []byte(strings.Replace(string(modern), `"LocationOrdinalValue":1`, `"LocationOrdinalValue":2`, 1))
	c, err := parseGenericDocument(other, DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/PowerSubsystem/PowerSupplies/PSU2", "Lenovo", "XCC")
	if err != nil {
		t.Fatal(err)
	}
	r.mergeDocument(c)
	count = 0
	for _, component := range r.Components {
		if component.Kind == ComponentPower {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("different physical slots merged: count=%d", count)
	}
}
