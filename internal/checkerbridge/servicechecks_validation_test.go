package checkerbridge

import (
	"testing"

	"github.com/infrahealth/desktop/internal/domain"
)

func TestHostFilesystemErrorsPointToConfigurationField(t *testing.T) {
	target := domain.Target{ID: "test", Name: "Test", CheckerKey: domain.CheckerServiceChecks, Endpoint: "example.test", CredentialProfileID: "profile", Configuration: map[string]string{"component": "host"}}
	for _, paths := range []string{"", "relative"} {
		target.Configuration["filesystemPaths"] = paths
		errors := (serviceChecksChecker{}).Validate(target)
		found := false
		for _, issue := range errors {
			if issue.Field == "configuration.filesystemPaths" {
				found = true
			}
		}
		if !found {
			t.Errorf("paths %q did not identify filesystem field: %+v", paths, errors)
		}
	}
}
