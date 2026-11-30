package domain

import "testing"

func TestAggregateStatusUsesOperationalPrecedence(t *testing.T) {
	tests := []struct {
		name     string
		statuses []HealthStatus
		want     HealthStatus
	}{
		{name: "empty has no evidence", want: StatusUnknown},
		{name: "all healthy", statuses: []HealthStatus{StatusOK, StatusOK}, want: StatusOK},
		{name: "unknown outranks ok", statuses: []HealthStatus{StatusOK, StatusUnknown}, want: StatusUnknown},
		{name: "warning outranks unknown", statuses: []HealthStatus{StatusUnknown, StatusWarning}, want: StatusWarning},
		{name: "critical outranks warning", statuses: []HealthStatus{StatusWarning, StatusCritical}, want: StatusCritical},
		{name: "invalid becomes unknown", statuses: []HealthStatus{StatusOK, HealthStatus("HEALTHY")}, want: StatusUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AggregateStatus(tt.statuses...); got != tt.want {
				t.Fatalf("AggregateStatus(%v) = %q, want %q", tt.statuses, got, tt.want)
			}
		})
	}
}

func TestNormalizeStatus(t *testing.T) {
	if got := NormalizeStatus(HealthStatus("HEALTHY")); got != StatusUnknown {
		t.Fatalf("NormalizeStatus invalid = %q, want %q", got, StatusUnknown)
	}
	if got := NormalizeStatus(StatusWarning); got != StatusWarning {
		t.Fatalf("NormalizeStatus warning = %q", got)
	}
}
