package main

import "testing"

func TestValidWebView2Version(t *testing.T) {
	for _, test := range []struct {
		value string
		valid bool
	}{
		{value: "1.0.0.0", valid: true},
		{value: "149.0.4022.98", valid: true},
		{value: "0.0.0.0", valid: false},
		{value: "", valid: false},
		{value: "unknown", valid: false},
		{value: "1.2.3", valid: false},
		{value: "1.2.3.4294967296", valid: false},
	} {
		t.Run(test.value, func(t *testing.T) {
			if got := validWebView2Version(test.value); got != test.valid {
				t.Fatalf("validWebView2Version(%q) = %v, want %v", test.value, got, test.valid)
			}
		})
	}
}
