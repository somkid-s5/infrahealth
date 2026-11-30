package checkerbridge

import (
	"github.com/infrahealth/desktop/internal/domain"
	"testing"
)

func TestOracleMissingServiceNamesTheEditableFormField(t *testing.T) {
	checker := newOracleChecker(nil)
	errors := checker.Validate(domain.Target{ID: "oracle-test", Name: "Oracle", CheckerKey: domain.CheckerOracle, Endpoint: "192.0.2.216", CredentialProfileID: "profile"})
	for _, item := range errors {
		if item.Code == "required" && item.Field == "configuration.serviceName" {
			return
		}
	}
	t.Fatalf("missing Service/SID must point to configuration.serviceName; got %#v", errors)
}

func TestOracleBasicFormUsesDefaultTimeout(t *testing.T) {
	checker := newOracleChecker(nil)
	target := domain.Target{ID: "oracle-test", Name: "Oracle", CheckerKey: domain.CheckerOracle, Endpoint: "192.0.2.216", CredentialProfileID: "profile", Configuration: map[string]string{"serviceName": "ORCL"}}
	if errors := checker.Validate(target); len(errors) != 0 {
		t.Fatalf("basic form must use valid defaults: %#v", errors)
	}
	target.Configuration["timeoutSeconds"] = "0"
	errors := checker.Validate(target)
	for _, item := range errors {
		if item.Field == "configuration.timeoutSeconds" {
			return
		}
	}
	t.Fatalf("invalid explicit timeout must point to the advanced input: %#v", errors)
}
