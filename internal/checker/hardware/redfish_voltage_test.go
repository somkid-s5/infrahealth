package hardware

import "testing"

func TestRedfishVoltageUsesAdvertisedThresholds(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       HealthStatus
	}{
		{"within limits", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"Health":null,"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240}}}`, StatusOK},
		{"above fatal", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":241,"Status":{"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240}}}`, StatusCritical},
		{"above warning", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":231,"Status":{"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240},"UpperCaution":{"Reading":230}}}`, StatusWarning},
		{"incomplete bounds", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200}}}`, StatusUnknown},
		{"unrecognized health", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"Health":"Mystery","State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240}}}`, StatusUnknown},
		{"single bound violated", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":190,"Status":{"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200}}}`, StatusCritical},
		{"inverted limits", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":240},"UpperFatal":{"Reading":200}}}`, StatusCritical},
		{"disabled measurement", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"State":"Disabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240}}}`, StatusUnknown},
		{"reported warning", `{"Name":"PSU voltage","ReadingType":"Voltage","Reading":220,"Status":{"Health":"Warning","State":"Enabled"},"Thresholds":{"LowerFatal":{"Reading":200},"UpperFatal":{"Reading":240}}}`, StatusWarning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := ParseRedfish([]byte(tc.body))
			if err != nil || r.Status != tc.want {
				t.Fatalf("got %s err=%v want %s components=%+v", r.Status, err, tc.want, r.Components)
			}
		})
	}
}

func TestRedfishVoltageLegacyArrayUsesCriticalBounds(t *testing.T) {
	r, err := ParseRedfish([]byte(`{"Name":"Power","Status":{"Health":"OK"},"Voltages":[{"Name":"12V","ReadingVolts":12.15,"LowerThresholdCritical":10.81,"UpperThresholdCritical":13.22,"Status":{"State":"Enabled"}}]}`))
	if err != nil || r.Status != StatusOK {
		t.Fatalf("voltage reading = %s err=%v components=%+v", r.Status, err, r.Components)
	}
	for _, c := range r.Components {
		if c.Name == "12V" && c.Kind != ComponentEnvironment {
			t.Fatalf("voltage sensor counted as a power supply: %+v", c)
		}
	}
}
