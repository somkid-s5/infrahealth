package activedirectory

import (
	"context"
	"testing"
)

func TestTimeStatusRequiresCompleteEvidence(t *testing.T) {
	runner := CommandRunnerFunc(func(context.Context, CommandSpec) (ProcessResult, error) {
		return ProcessResult{Stdout: `{"source":"","lastSync":"","service":"Running"}`}, nil
	})
	result := &TimeHealth{Status: StatusOK}
	readTimeStatus(context.Background(), runner, "dc.example.test", result)
	if result.Status != StatusUnknown {
		t.Fatalf("incomplete time evidence must be unknown, got %s", result.Status)
	}
}

func TestDNSAndTimeRejectInvalidHosts(t *testing.T) {
	if result := checkDNS(context.Background(), "", "dc.example.test"); result.Status != StatusUnknown {
		t.Fatalf("invalid domain must be unknown, got %s", result.Status)
	}
	if result := checkTime(context.Background(), ""); result.Status != StatusUnknown {
		t.Fatalf("invalid host must be unknown, got %s", result.Status)
	}
}
