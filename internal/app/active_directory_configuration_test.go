package app

import (
	"context"
	"strings"
	"testing"

	"github.com/infrahealth/desktop/internal/checkerbridge"
	"github.com/infrahealth/desktop/internal/domain"
)

func TestServiceStoresNonDomainADSettingsWithoutCredentialMaterial(t *testing.T) {
	service, store, provider := newServiceTest(t, nil)
	service.checkers[domain.CheckerActiveDirectory] = checkerbridge.FeatureCheckers(provider)[domain.CheckerActiveDirectory]
	ctx := context.Background()
	input := TargetInput{Name: "Remote AD", CheckerKey: domain.CheckerActiveDirectory, Endpoint: "example.test", Enabled: true, Configuration: map[string]string{"authenticationMode": "credential"}}
	if _, validation, err := service.SaveTarget(ctx, input); err != nil || len(validation) < 3 {
		t.Fatalf("incomplete AD settings must fail before storage: err=%v fields=%v", err, validation)
	}
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "Domain reader", Kind: domain.CredentialKindWindows, Username: `EXAMPLE\reader`, Password: "synthetic-domain-password"})
	if err != nil || len(validation) > 0 {
		t.Fatal("could not create test profile")
	}
	input.CredentialProfileID = profile.ID
	input.Configuration["domain"] = "example.test"
	input.Configuration["controller"] = "dc01.example.test"
	target, validation, err := service.SaveTarget(ctx, input)
	if err != nil || len(validation) > 0 {
		t.Fatalf("valid AD settings rejected: %v %v", err, validation)
	}
	var configuration, reference string
	if err := store.DB().QueryRowContext(ctx, "SELECT configuration_json,credential_profile_id FROM targets WHERE id=?", target.ID).Scan(&configuration, &reference); err != nil {
		t.Fatal(err)
	}
	if reference != profile.ID || !strings.Contains(configuration, `"authenticationMode":"credential"`) || strings.Contains(configuration, "synthetic-domain-password") || strings.Contains(configuration, "reader") {
		t.Fatal("AD configuration did not preserve the credential reference boundary")
	}
}
