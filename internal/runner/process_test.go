package runner

import (
	"strings"
	"testing"
)

func TestExecStarterRejectsCredentialArgumentsBeforeStartingProcess(t *testing.T) {
	_, err := (ExecStarter{}).Start("executable-that-must-not-start", []string{"--password=process-secret-marker"})
	if err == nil {
		t.Fatal("credential-bearing process arguments were accepted")
	}
	if err.Error() != "worker process arguments are not allowed" {
		t.Fatalf("error = %v, want argument validation failure", err)
	}
	if strings.Contains(err.Error(), "process-secret-marker") {
		t.Fatalf("validation error leaked rejected argument: %v", err)
	}
}
