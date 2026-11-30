package app

import (
	"context"
	"encoding/json"
	"github.com/infrahealth/desktop/internal/checkerbridge"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"strings"
	"testing"
)

func transferFixture(t *testing.T) (*Service, string) {
	t.Helper()
	s, _, _ := newServiceTest(t, nil)
	ctx := context.Background()
	p, v, e := s.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "shared", Kind: domain.CredentialKindWindows, Username: "operator", Password: "transfer-secret-marker"})
	if e != nil || len(v) > 0 {
		t.Fatal("profile setup failed")
	}
	_, v, e = s.SaveTarget(ctx, TargetInput{Name: "server", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true, CredentialProfileID: p.ID})
	if e != nil || len(v) > 0 {
		t.Fatal("target setup failed")
	}
	file, e := s.ExportConfiguration(ctx, "test-passphrase")
	if e != nil {
		t.Fatal(e)
	}
	return s, file
}

type trackingImportCredentials struct {
	credential.Provider
	references []string
}

func (p *trackingImportCredentials) Put(ctx context.Context, reference string, material credential.Material) error {
	p.references = append(p.references, reference)
	return p.Provider.Put(ctx, reference, material)
}
func TestConfigurationDatabaseFailureRemovesImportedCredentials(t *testing.T) {
	_, file := transferFixture(t)
	service, store, memory := newServiceTest(t, nil)
	provider := &trackingImportCredentials{Provider: memory}
	service.credentials = provider
	if _, err := store.DB().Exec(`CREATE TRIGGER reject_config BEFORE INSERT ON targets BEGIN SELECT RAISE(ABORT,'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ImportConfiguration(context.Background(), file, "test-passphrase"); err == nil {
		t.Fatal("database failure ignored")
	}
	profiles, _ := store.ListCredentialProfiles(context.Background())
	targets, _ := store.ListTargets(context.Background())
	if len(profiles)+len(targets) != 0 {
		t.Fatal("transaction left partial records")
	}
	if len(provider.references) != 1 {
		t.Fatal("credential rollback was not exercised")
	}
	for _, ref := range provider.references {
		if _, err := memory.Get(context.Background(), ref); err == nil {
			t.Fatal("credential survived failed transaction")
		}
	}
}
func TestConfigurationImportRejectsReservedRun(t *testing.T) {
	_, file := transferFixture(t)
	service, _, _ := newServiceTest(t, nil)
	service.active["reserved-target"] = "pending-run"
	if _, err := service.ImportConfiguration(context.Background(), file, "test-passphrase"); err == nil {
		t.Fatal("import raced with reserved run")
	}
}
func TestEncryptedConfigurationRoundTripAndDuplicateImport(t *testing.T) {
	_, file := transferFixture(t)
	if strings.Contains(file, "transfer-secret-marker") || strings.Contains(file, "operator") || strings.Contains(file, "localhost") {
		t.Fatal("export exposed plaintext")
	}
	s, store, creds := newServiceTest(t, nil)
	ctx := context.Background()
	result, e := s.ImportConfiguration(ctx, file, "test-passphrase")
	if e != nil || result.TargetsAdded != 1 || result.ProfilesAdded != 1 {
		t.Fatalf("import %+v %v", result, e)
	}
	targets, e := store.ListTargets(ctx)
	if e != nil || len(targets) != 1 {
		t.Fatal("targets missing")
	}
	profile, e := store.GetCredentialProfile(ctx, targets[0].CredentialProfileID)
	if e != nil {
		t.Fatal(e)
	}
	material, e := creds.Get(ctx, profile.ProviderRef)
	if e != nil || material.Password != "transfer-secret-marker" {
		t.Fatal("credentials did not transfer")
	}
	again, e := s.ImportConfiguration(ctx, file, "test-passphrase")
	if e != nil || again.TargetsAdded != 0 || again.TargetsSkipped != 1 {
		t.Fatalf("repeat import %+v %v", again, e)
	}
}

func TestImportConfigurationFromEarlierPublicPreview(t *testing.T) {
	_, file := transferFixture(t)
	plain, err := decryptConfiguration(file, "test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	var bundle ConfigurationBundle
	if err := json.Unmarshal(plain, &bundle); err != nil {
		t.Fatal(err)
	}
	bundle.Profiles = nil
	bundle.Targets[0].CheckerKey = domain.CheckerKey(string([]byte{116, 114, 100, 45, 97, 112, 105}))
	bundle.Targets[0].Endpoint = "https://example.test/health"
	bundle.Targets[0].CredentialKey = ""
	bundle.Targets[0].Configuration = map[string]string{"component": "http-health"}
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	file, err = encryptConfiguration(data, "test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	s, store, _ := newServiceTest(t, nil)
	s.checkers[domain.CheckerServiceChecks] = checkerbridge.FeatureCheckers()[domain.CheckerServiceChecks]
	if _, err := s.ImportConfiguration(context.Background(), file, "test-passphrase"); err != nil {
		t.Fatal(err)
	}
	targets, err := store.ListTargets(context.Background())
	if err != nil || len(targets) != 1 || targets[0].CheckerKey != domain.CheckerServiceChecks {
		t.Fatalf("imported targets: %+v, %v", targets, err)
	}
}
func TestWrongPasswordAndTamperingLeaveDestinationEmpty(t *testing.T) {
	_, file := transferFixture(t)
	s, store, _ := newServiceTest(t, nil)
	ctx := context.Background()
	if _, e := s.ImportConfiguration(ctx, file, "wrong-password"); e == nil {
		t.Fatal("wrong password accepted")
	}
	var wrapper encryptedConfiguration
	_ = json.Unmarshal([]byte(file), &wrapper)
	wrapper.Data = "AAAA"
	bad, _ := json.Marshal(wrapper)
	if _, e := s.ImportConfiguration(ctx, string(bad), "test-passphrase"); e == nil {
		t.Fatal("damaged file accepted")
	}
	targets, _ := store.ListTargets(ctx)
	profiles, _ := store.ListCredentialProfiles(ctx)
	if len(targets)+len(profiles) != 0 {
		t.Fatal("failed import changed destination")
	}
}
func TestInvalidTargetRollsBackWholeConfiguration(t *testing.T) {
	_, file := transferFixture(t)
	plain, e := decryptConfiguration(file, "test-passphrase")
	if e != nil {
		t.Fatal(e)
	}
	var bundle ConfigurationBundle
	_ = json.Unmarshal(plain, &bundle)
	bundle.Targets = append(bundle.Targets, ConfigurationTarget{Name: "broken", CheckerKey: "invalid", Endpoint: "localhost"})
	data, _ := json.Marshal(bundle)
	file, e = encryptConfiguration(data, "test-passphrase")
	if e != nil {
		t.Fatal(e)
	}
	s, store, _ := newServiceTest(t, nil)
	if _, e = s.ImportConfiguration(context.Background(), file, "test-passphrase"); e == nil {
		t.Fatal("invalid checker accepted")
	}
	targets, _ := store.ListTargets(context.Background())
	profiles, _ := store.ListCredentialProfiles(context.Background())
	if len(targets)+len(profiles) != 0 {
		t.Fatal("partial package persisted")
	}
}
