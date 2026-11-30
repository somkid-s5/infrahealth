package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/persistence"
	"github.com/infrahealth/desktop/internal/report"
)

type workerFunc func(context.Context, domain.WorkerRequest, func(domain.ProgressEvent)) (domain.Result, error)

func (f workerFunc) Run(ctx context.Context, request domain.WorkerRequest, sink func(domain.ProgressEvent)) (domain.Result, error) {
	return f(ctx, request, sink)
}

type fingerprintProbeFunc func(context.Context, domain.Target) (string, error)

func (f fingerprintProbeFunc) Probe(ctx context.Context, target domain.Target) (string, error) {
	return f(ctx, target)
}

func TestTargetExecutionTimeoutCoversOracleReadOnlyProbeSequence(t *testing.T) {
	requested := 30 * time.Second
	if got := targetExecutionTimeout(domain.Target{CheckerKey: domain.CheckerDeterministic}, requested); got != requested {
		t.Fatalf("deterministic target timeout changed to %s", got)
	}

	oracle := domain.Target{CheckerKey: domain.CheckerOracle, Configuration: map[string]string{"timeoutSeconds": "30"}}
	if got := targetExecutionTimeout(oracle, requested); got != 6*time.Minute {
		t.Fatalf("Oracle 30-second operation timeout produced %s, want 6 minutes for the full read-only sequence", got)
	}
	oracle.Configuration["timeoutSeconds"] = "120"
	if got := targetExecutionTimeout(oracle, requested); got != 24*time.Minute {
		t.Fatalf("Oracle 120-second operation timeout produced %s, want 24 minutes", got)
	}
	oracle.Configuration["timeoutSeconds"] = "300"
	if got := targetExecutionTimeout(oracle, requested); got != oracleMaximumRunTimeout {
		t.Fatalf("Oracle overall execution budget was not bounded: %s", got)
	}
	if got := targetExecutionTimeout(oracle, 40*time.Minute); got != 40*time.Minute {
		t.Fatalf("explicit longer run timeout was reduced to %s", got)
	}
}

func TestRedfishWorkerTimeoutCoversMultiRequestCollection(t *testing.T) {
	target := domain.Target{CheckerKey: domain.CheckerHardware, Configuration: map[string]string{"platform": "ilo-redfish", "timeoutSeconds": "20"}}
	if got := targetExecutionTimeout(target, 30*time.Second); got < 70*time.Second {
		t.Fatalf("worker timeout %s ends before multi-request collection", got)
	}
	target.Configuration["platform"] = "oracle-ilom"
	if got := targetExecutionTimeout(target, 30*time.Second); got < 70*time.Second {
		t.Fatalf("ILOM worker timeout %s ends before multi-request collection", got)
	}
	target.Configuration["platform"] = "xcc-redfish"
	if got := targetExecutionTimeout(target, 30*time.Second); got < 190*time.Second {
		t.Fatalf("XCC worker timeout %s ends before extended inventory collection", got)
	}
	target.Configuration["platform"] = "fabric-os"
	if got := targetExecutionTimeout(target, 30*time.Second); got != 30*time.Second {
		t.Fatalf("Fabric timeout changed unexpectedly: %s", got)
	}
}

type failingProfileStore struct {
	StateStore
	saveErr   error
	deleteErr error
}

func (s failingProfileStore) SaveCredentialProfile(ctx context.Context, profile domain.CredentialProfile) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.StateStore.SaveCredentialProfile(ctx, profile)
}

func (s failingProfileStore) DeleteCredentialProfile(ctx context.Context, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	return s.StateStore.DeleteCredentialProfile(ctx, id)
}

type recordingCredentialProvider struct {
	credential.Provider
	lastPutReference string
}

func (p *recordingCredentialProvider) Put(ctx context.Context, reference string, material credential.Material) error {
	p.lastPutReference = reference
	return p.Provider.Put(ctx, reference, material)
}

func newServiceTest(t *testing.T, worker WorkerClient) (*Service, *persistence.Store, *credential.MemoryProvider) {
	t.Helper()
	store, err := persistence.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	creds := credential.NewMemoryProvider()
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	service, err := NewService(ServiceOptions{Store: store, Credentials: creds, Workers: worker, Checkers: map[domain.CheckerKey]domain.Checker{domain.CheckerDeterministic: DeterministicChecker{}}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return service, store, creds
}

func TestServiceConfiguresWithoutPersistingCredentialMaterial(t *testing.T) {
	service, store, creds := newServiceTest(t, nil)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "operator", Kind: domain.CredentialKindWindows, Username: "user", Password: "plain-secret"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("SaveCredentialProfile() = %#v, %v, %v", profile, validation, err)
	}
	stored, err := store.GetCredentialProfile(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ProviderRef == "" || stored.ProviderRef == "plain-secret" {
		t.Fatalf("unsafe provider reference: %#v", stored)
	}
	material, err := creds.Get(ctx, profile.ProviderRef)
	if err != nil || material.Password != "plain-secret" {
		t.Fatalf("credential provider material = %#v, %v", material, err)
	}
	var persisted string
	if err := store.DB().QueryRowContext(ctx, "SELECT name || '|' || kind || '|' || provider_ref || '|' || account_hint FROM credential_profiles WHERE id = ?", profile.ID).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted == "" || containsSecret(persisted, "plain-secret") {
		t.Fatalf("SQLite contains credential material: %q", persisted)
	}

	bad, fieldErrors, err := service.SaveTarget(ctx, TargetInput{Name: "bad", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Configuration: map[string]string{"password": "plain-secret"}, Enabled: true})
	if err != nil || len(fieldErrors) == 0 || bad.ID == "" {
		t.Fatalf("secret Target validation = %#v, %#v, %v", bad, fieldErrors, err)
	}
	good, fieldErrors, err := service.SaveTarget(ctx, TargetInput{Name: "local", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", CredentialProfileID: profile.ID, Enabled: true})
	if err != nil || len(fieldErrors) != 0 {
		t.Fatalf("valid Target save = %#v, %#v, %v", good, fieldErrors, err)
	}
	dashboard, err := service.GetDashboard(ctx)
	if err != nil || !dashboard.Configured || dashboard.TargetCount != 1 || dashboard.CredentialCount != 1 {
		t.Fatalf("dashboard = %#v, %v", dashboard, err)
	}
}

func TestServiceValidatesCredentialKindAndMaterial(t *testing.T) {
	service, _, _ := newServiceTest(t, nil)
	ctx := context.Background()
	if _, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "legacy", Kind: "generic", Username: "operator", Password: "secret"}); err != nil || len(validation) != 1 || validation[0].Field != "kind" {
		t.Fatalf("unsupported credential kind validation = %#v, %v", validation, err)
	}
	if _, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "ssh", Kind: domain.CredentialKindSSH}); err != nil || len(validation) != 2 {
		t.Fatalf("SSH material validation = %#v, %v", validation, err)
	}
	if _, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "secret", Kind: domain.CredentialKindSecret, Username: "operator", Token: "token"}); err != nil || len(validation) != 0 {
		t.Fatalf("valid SecretStore material = %#v, %v", validation, err)
	}
}

func TestServiceCredentialProfileEditPreservesBlankSecretFields(t *testing.T) {
	service, _, credentials := newServiceTest(t, nil)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{
		Name: "operator", Kind: domain.CredentialKindWindows, Username: "old-user", Password: "old-password", Token: "old-token", PrivateKey: "old-key",
	})
	if err != nil || len(validation) != 0 {
		t.Fatalf("initial profile = %#v, %#v, %v", profile, validation, err)
	}
	if _, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{ID: profile.ID, Name: "renamed", Kind: domain.CredentialKindWindows, Username: "new-user"}); err != nil || len(validation) != 0 {
		t.Fatalf("partial profile edit = %#v, %v", validation, err)
	}
	material, err := credentials.Get(ctx, profile.ProviderRef)
	if err != nil {
		t.Fatal(err)
	}
	if material.Username != "new-user" || material.Password != "old-password" || material.Token != "old-token" || material.PrivateKey != "old-key" {
		t.Fatalf("partial profile edit erased stored material: %#v", material)
	}
	if _, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{ID: profile.ID, Name: "renamed", Kind: domain.CredentialKindSSH, Username: "new-user"}); err != nil || len(validation) != 1 || validation[0].Field != "privateKey" {
		t.Fatalf("credential kind change without material = %#v, %v", validation, err)
	}
}

func TestServiceRejectsInconsistentRunScopeSelectors(t *testing.T) {
	service, _, _ := newServiceTest(t, nil)
	target, validation, err := service.SaveTarget(context.Background(), TargetInput{Name: "scope guard", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("save Target = %#v, %#v, %v", target, validation, err)
	}
	cases := []struct {
		name string
		plan RunPlan
	}{
		{name: "omitted scope has no target", plan: RunPlan{}},
		{name: "unknown scope", plan: RunPlan{Scope: "INVALID"}},
		{name: "target scope has multiple IDs", plan: RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID, target.ID}}},
		{name: "target scope has checker selector", plan: RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}, CheckerKey: domain.CheckerDeterministic}},
		{name: "checker scope has target IDs", plan: RunPlan{Scope: domain.ScopeChecker, CheckerKey: domain.CheckerDeterministic, TargetIDs: []string{target.ID}}},
		{name: "all scope has target IDs", plan: RunPlan{Scope: domain.ScopeAll, TargetIDs: []string{target.ID}}},
		{name: "all scope has checker selector", plan: RunPlan{Scope: domain.ScopeAll, CheckerKey: domain.CheckerDeterministic}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := service.StartRun(context.Background(), test.plan, nil); err == nil {
				t.Fatal("StartRun() unexpectedly accepted inconsistent scope selectors")
			}
		})
	}
	history, err := service.ListHistory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Fatalf("invalid run plans persisted %d run(s)", len(history))
	}
}

func TestServiceNormalizesAndProtectsLegacyOracleCredentialReferences(t *testing.T) {
	service, store, _ := newServiceTest(t, nil)
	ctx := context.Background()
	for index, reference := range []struct {
		key    string
		useRef bool
	}{
		{key: "sshCredentialProfileID"},
		{key: "sshCredentialProfileId"},
		{key: "sshCredentialRef", useRef: true},
		{key: "sshCredentialID", useRef: true},
	} {
		profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: fmt.Sprintf("oracle-%d", index), Kind: domain.CredentialKindSecret, Username: "monitor", Password: "local-secret"})
		if err != nil || len(validation) != 0 {
			t.Fatalf("save profile = %#v, %#v, %v", profile, validation, err)
		}
		value := profile.ID
		if reference.useRef {
			value = profile.ProviderRef
		}
		target, validation, err := service.SaveTarget(ctx, TargetInput{Name: fmt.Sprintf("oracle target %d", index), CheckerKey: domain.CheckerOracle, Endpoint: "oracle.example.invalid:1521", Configuration: map[string]string{reference.key: value}, Enabled: true})
		if err != nil || len(validation) != 0 {
			t.Fatalf("save Oracle Target for %s = %#v, %#v, %v", reference.key, target, validation, err)
		}
		if target.Configuration["sshCredentialProfileID"] != profile.ID {
			t.Fatalf("Oracle SSH profile was not canonicalized: %#v", target.Configuration)
		}
		for _, alias := range []string{"sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"} {
			if _, exists := target.Configuration[alias]; exists {
				t.Fatalf("legacy reference %q was retained: %#v", alias, target.Configuration)
			}
		}
		if err := service.DeleteCredentialProfile(ctx, profile.ID); err == nil {
			t.Fatalf("DeleteCredentialProfile() allowed deleting referenced profile %q", profile.ID)
		}
		if err := store.DeleteTarget(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServiceDeleteCredentialProfileProtectsLegacyProviderReference(t *testing.T) {
	service, store, credentials := newServiceTest(t, nil)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "legacy oracle ssh", Kind: domain.CredentialKindSSH, Username: "oracle", PrivateKey: "private-key-material"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("save profile = %#v, %#v, %v", profile, validation, err)
	}
	for _, key := range []string{"sshCredentialRef", "sshCredentialID"} {
		target := domain.Target{ID: "legacy-" + key, Name: "legacy Oracle target", CheckerKey: domain.CheckerOracle, Endpoint: "oracle.example.invalid:1521", Configuration: map[string]string{key: profile.ProviderRef}, Enabled: true, Transport: domain.DefaultTransportPolicy(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
		if err := store.SaveTarget(ctx, target); err != nil {
			t.Fatal(err)
		}
		if err := service.DeleteCredentialProfile(ctx, profile.ID); err == nil {
			t.Fatalf("DeleteCredentialProfile() allowed deleting profile referenced by %s", key)
		}
		if _, err := credentials.Get(ctx, profile.ProviderRef); err != nil {
			t.Fatalf("credential material was deleted through %s: %v", key, err)
		}
		if err := store.DeleteTarget(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServiceResolvesLegacyOracleCredentialReferenceAliases(t *testing.T) {
	service, _, _ := newServiceTest(t, nil)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "legacy Oracle SSH", Kind: domain.CredentialKindSSH, Username: "oracle", PrivateKey: "private-key-material"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("save profile = %#v, %#v, %v", profile, validation, err)
	}
	for _, key := range []string{"sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"} {
		for _, reference := range []string{profile.ID, profile.ProviderRef} {
			target := domain.Target{CheckerKey: domain.CheckerOracle, Configuration: map[string]string{key: reference}}
			resolved, resolveErr := service.resolveOracleSSHCredentialProfile(ctx, target)
			if resolveErr != nil {
				t.Fatalf("resolve %s=%q: %v", key, reference, resolveErr)
			}
			if resolved.Configuration["sshCredentialProfileID"] != profile.ProviderRef {
				t.Fatalf("resolved %s=%q to %#v, want provider reference", key, reference, resolved.Configuration)
			}
			if len(resolved.Configuration) != 1 {
				t.Fatalf("resolved legacy aliases were not removed: %#v", resolved.Configuration)
			}
		}
	}
}

func TestServiceRollsBackCredentialMaterialWhenProfilePersistenceFails(t *testing.T) {
	service, store, credentials := newServiceTest(t, nil)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "existing", Kind: domain.CredentialKindWindows, Username: "old-user", Password: "old-password"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("initial profile = %#v, %#v, %v", profile, validation, err)
	}
	service.store = failingProfileStore{StateStore: store, saveErr: errors.New("simulated SQLite save failure")}
	if _, _, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{ID: profile.ID, Name: "existing", Kind: domain.CredentialKindWindows, Username: "new-user", Password: "new-password"}); err == nil {
		t.Fatal("profile persistence failure was not returned")
	}
	material, err := credentials.Get(ctx, profile.ProviderRef)
	if err != nil || material.Username != "old-user" || material.Password != "old-password" {
		t.Fatalf("old credential material was not restored: %#v, %v", material, err)
	}

	spy := &recordingCredentialProvider{Provider: credentials}
	service.credentials = spy
	if _, _, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "new", Kind: domain.CredentialKindWindows, Username: "new-user", Password: "new-password"}); err == nil {
		t.Fatal("new profile persistence failure was not returned")
	}
	if spy.lastPutReference == "" {
		t.Fatal("credential provider write was not observed")
	}
	if _, err := credentials.Get(ctx, spy.lastPutReference); !errors.Is(err, credential.ErrNotFound) {
		t.Fatalf("orphan credential material remained after failed create: %v", err)
	}
}

func TestServiceRejectsConfigurationMutationWhileTargetIsRunning(t *testing.T) {
	entered := make(chan struct{})
	finish := make(chan struct{})
	worker := workerFunc(func(ctx context.Context, request domain.WorkerRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		close(entered)
		select {
		case <-finish:
			return domain.Result{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, CheckerKey: request.Run.Target.CheckerKey, Status: domain.StatusOK, Summary: "completed"}, nil
		case <-ctx.Done():
			return domain.Result{}, ctx.Err()
		}
	})
	service, _, _ := newServiceTest(t, worker)
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "active profile", Kind: domain.CredentialKindWindows, Username: "operator", Password: "secret"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("save profile = %#v, %#v, %v", profile, validation, err)
	}
	target, validation, err := service.SaveTarget(ctx, TargetInput{Name: "active target", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", CredentialProfileID: profile.ID, Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("save Target = %#v, %#v, %v", target, validation, err)
	}
	finished := make(chan error, 1)
	go func() {
		_, runErr := service.StartRun(ctx, RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
		finished <- runErr
	}()
	<-entered
	if _, _, err := service.SaveTarget(ctx, TargetInput{ID: target.ID, Name: "renamed", CheckerKey: target.CheckerKey, Endpoint: target.Endpoint, CredentialProfileID: profile.ID, Enabled: true}); err == nil {
		t.Fatal("SaveTarget() changed a Target during its active run")
	}
	if err := service.DeleteTarget(ctx, target.ID); err == nil {
		t.Fatal("DeleteTarget() deleted a Target during its active run")
	}
	if _, _, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{ID: profile.ID, Name: profile.Name, Kind: profile.Kind, Username: "changed", Password: "changed"}); err == nil {
		t.Fatal("SaveCredentialProfile() changed credentials used by an active run")
	}
	close(finish)
	if err := <-finished; err != nil {
		t.Fatalf("StartRun() = %v", err)
	}
}

func TestServiceSSHFingerprintRequiresObservationBeforePersistence(t *testing.T) {
	service, store, _ := newServiceTest(t, nil)
	service.fingerprintProbe = fingerprintProbeFunc(func(_ context.Context, target domain.Target) (string, error) {
		if target.Endpoint != "server.example.invalid" {
			t.Fatalf("probe target endpoint = %q", target.Endpoint)
		}
		return "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", nil
	})
	ctx := context.Background()
	target, validation, err := service.SaveTarget(ctx, TargetInput{Name: "Linux host", CheckerKey: domain.CheckerDeterministic, Endpoint: "server.example.invalid", Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("target = %#v, %#v, %v", target, validation, err)
	}
	if _, err := service.ConfirmTargetSSHFingerprint(ctx, target.ID, "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="); err == nil {
		t.Fatal("manual fingerprint confirmation succeeded without an observation")
	}
	observed, err := service.ObserveTargetSSHFingerprint(ctx, target.ID)
	if err != nil || observed != "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("observed fingerprint = %q, %v", observed, err)
	}
	if stored, err := store.GetTargetSSHFingerprint(ctx, target.ID); err != nil || stored != "" {
		t.Fatalf("observation was persisted before confirmation: %q, %v", stored, err)
	}
	saved, err := service.ConfirmTargetSSHFingerprint(ctx, target.ID, observed)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Transport.SSHFingerprint != observed {
		t.Fatalf("confirmed target pin = %q, want %q", saved.Transport.SSHFingerprint, observed)
	}
	if stored, err := store.GetTargetSSHFingerprint(ctx, target.ID); err != nil || stored != observed {
		t.Fatalf("confirmed fingerprint = %q, %v", stored, err)
	}
}

func TestServiceRunsAndPersistsNormalizedResult(t *testing.T) {
	var requests int
	service, _, _ := newServiceTest(t, workerFunc(func(_ context.Context, request domain.WorkerRequest, sink func(domain.ProgressEvent)) (domain.Result, error) {
		requests++
		sink(domain.ProgressEvent{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, Phase: "collecting", Percent: 50})
		return domain.Result{RunID: request.Run.RunID, TargetID: request.Run.Target.ID, CheckerKey: request.Run.Target.CheckerKey, Status: domain.HealthStatus("HEALTHY"), Summary: "normalized"}, nil
	}))
	target, validation, err := service.SaveTarget(context.Background(), TargetInput{Name: "local", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("target = %#v, %#v, %v", target, validation, err)
	}
	var progress []domain.ProgressEvent
	snapshot, err := service.StartRun(context.Background(), RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, func(event domain.ProgressEvent) { progress = append(progress, event) })
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || len(progress) != 2 || progress[len(progress)-1].Total != 1 || progress[len(progress)-1].Completed != 1 || snapshot.Run.State != domain.RunCompleted || snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("run = %#v, progress = %#v, requests = %d", snapshot, progress, requests)
	}
}

func TestServiceCredentialLookupFailureCompletesTargetProgress(t *testing.T) {
	service, _, creds := newServiceTest(t, workerFunc(func(_ context.Context, _ domain.WorkerRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		return domain.Result{}, errors.New("worker should not run when credentials are unavailable")
	}))
	ctx := context.Background()
	profile, validation, err := service.SaveCredentialProfile(ctx, CredentialProfileInput{Name: "missing material", Kind: domain.CredentialKindWindows, Username: "operator", Password: "temporary"})
	if err != nil || len(validation) != 0 {
		t.Fatalf("profile = %#v, %#v, %v", profile, validation, err)
	}
	target, validation, err := service.SaveTarget(ctx, TargetInput{Name: "credential target", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", CredentialProfileID: profile.ID, Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("target = %#v, %#v, %v", target, validation, err)
	}
	if err := creds.Delete(ctx, profile.ProviderRef); err != nil {
		t.Fatal(err)
	}
	var progress []domain.ProgressEvent
	snapshot, err := service.StartRun(ctx, RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, func(event domain.ProgressEvent) {
		progress = append(progress, event)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(progress) != 1 || progress[0].Phase != "COMPLETED" || progress[0].Completed != 1 || progress[0].Remaining != 0 || snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("credential lookup progress = %#v, snapshot = %#v", progress, snapshot)
	}
}

func TestServiceUpdatesExistingTargetConfiguration(t *testing.T) {
	service, _, _ := newServiceTest(t, nil)
	ctx := context.Background()
	target, validation, err := service.SaveTarget(ctx, TargetInput{Name: "original", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Configuration: map[string]string{"region": "one"}, Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("initial target = %#v, %#v, %v", target, validation, err)
	}
	updated, validation, err := service.SaveTarget(ctx, TargetInput{ID: target.ID, Name: "updated", CheckerKey: domain.CheckerDeterministic, Endpoint: "127.0.0.1", Configuration: map[string]string{"region": "two"}, Enabled: false})
	if err != nil || len(validation) != 0 {
		t.Fatalf("updated target = %#v, %#v, %v", updated, validation, err)
	}
	if updated.ID != target.ID || updated.Name != "updated" || updated.Endpoint != "127.0.0.1" || updated.Configuration["region"] != "two" || updated.Enabled {
		t.Fatalf("target update = %#v", updated)
	}
	if updated.CreatedAt.IsZero() || !updated.UpdatedAt.After(target.UpdatedAt) && !updated.UpdatedAt.Equal(target.UpdatedAt) {
		t.Fatalf("target timestamps not preserved/updated: before=%v after=%v", target, updated)
	}
}

func TestServiceConvertsWorkerErrorToDisplaySafeUnknownResult(t *testing.T) {
	service, _, _ := newServiceTest(t, workerFunc(func(_ context.Context, _ domain.WorkerRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		return domain.Result{}, errors.New("worker failed password=secret-value")
	}))
	target, validation, err := service.SaveTarget(context.Background(), TargetInput{Name: "worker error", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("target = %#v, %#v, %v", target, validation, err)
	}
	snapshot, err := service.StartRun(context.Background(), RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Results) != 1 || snapshot.Results[0].Status != domain.StatusUnknown || strings.Contains(snapshot.Results[0].Summary, "secret-value") {
		t.Fatalf("worker error result = %#v", snapshot.Results)
	}
}

func TestServiceCancellationFinalizesUnknownResult(t *testing.T) {
	var cancel context.CancelFunc
	service, _, _ := newServiceTest(t, workerFunc(func(ctx context.Context, request domain.WorkerRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		cancel()
		<-ctx.Done()
		return domain.UnknownResult(request.Run.RunID, request.Run.Target, "Cancelled by operator", time.Now().UTC()), ctx.Err()
	}))
	target, _, err := service.SaveTarget(context.Background(), TargetInput{Name: "cancel me", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancelContext := context.WithCancel(context.Background())
	cancel = cancelContext
	snapshot, err := service.StartRun(ctx, RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Run.State != domain.RunCancelled || len(snapshot.Results) != 1 || snapshot.Results[0].Status != domain.StatusUnknown {
		t.Fatalf("cancelled run = %#v", snapshot)
	}
}

func TestServiceExposesPersistedHistoryIssuesActivityAndExports(t *testing.T) {
	base := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	invocations := 0
	service, _, _ := newServiceTest(t, workerFunc(func(_ context.Context, request domain.WorkerRequest, _ func(domain.ProgressEvent)) (domain.Result, error) {
		invocations++
		status := domain.StatusWarning
		if invocations == 2 {
			status = domain.StatusOK
		}
		started := base.Add(time.Duration(invocations) * time.Hour)
		completed := started.Add(time.Minute)
		result := domain.Result{
			RunID: request.Run.RunID, TargetID: request.Run.Target.ID, CheckerKey: request.Run.Target.CheckerKey,
			Status: status, StartedAt: started, CompletedAt: completed, Summary: string(status) + " result",
		}
		if status == domain.StatusWarning {
			result.Findings = []domain.Finding{{Code: "latency", Title: "Latency elevated", Detail: "response exceeded threshold", Severity: status}}
		}
		return result, nil
	}))
	target, validation, err := service.SaveTarget(context.Background(), TargetInput{Name: "report target", CheckerKey: domain.CheckerDeterministic, Endpoint: "localhost", Enabled: true})
	if err != nil || len(validation) != 0 {
		t.Fatalf("target = %#v, %#v, %v", target, validation, err)
	}

	first, err := service.StartRun(context.Background(), RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := service.ListIssues(context.Background())
	if err != nil || len(issues) != 1 || issues[0].Status != domain.StatusWarning || issues[0].RunID != first.Run.ID {
		t.Fatalf("issues after warning = %#v, %v", issues, err)
	}

	second, err := service.StartRun(context.Background(), RunPlan{Scope: domain.ScopeTarget, TargetIDs: []string{target.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Run.ID == first.Run.ID {
		t.Fatal("second run reused the first run ID")
	}
	history, err := service.ListHistory(context.Background())
	if err != nil || len(history) != 2 {
		t.Fatalf("history = %#v, %v; want two immutable snapshots", history, err)
	}
	issues, err = service.ListIssues(context.Background())
	if err != nil || len(issues) != 0 {
		t.Fatalf("issues after later OK = %#v, %v; want cleared issue", issues, err)
	}

	if err := service.RecordActivity(context.Background(), report.ActivityEvent{Kind: "config.saved", Title: "Target saved", Detail: "token=activity-secret", TargetID: target.ID, At: base}); err != nil {
		t.Fatal(err)
	}
	activity, err := service.ListActivity(context.Background())
	manualEvent := false
	for _, event := range activity {
		if event.Kind != "config.saved" {
			continue
		}
		manualEvent = true
		if strings.Contains(event.Detail, "activity-secret") {
			t.Fatalf("activity event leaked secret: %#v", event)
		}
	}
	if err != nil || !manualEvent {
		t.Fatalf("activity = %#v, %v; want sanitized local event", activity, err)
	}

	jsonReport, err := service.ExportJSON(context.Background(), first.Run.ID)
	if err != nil || !json.Valid(jsonReport) || !strings.Contains(string(jsonReport), `"schemaVersion": 1`) {
		t.Fatalf("JSON export = %s, %v", jsonReport, err)
	}
	htmlReport, err := service.ExportHTML(context.Background(), first.Run.ID)
	if err != nil || !strings.HasPrefix(string(htmlReport), "<!doctype html>") || !strings.Contains(string(htmlReport), "WARNING result") {
		t.Fatalf("HTML export = %s, %v", htmlReport, err)
	}
	combined, err := service.ExportRun(context.Background(), first.Run.ID, "json")
	if err != nil || combined != string(jsonReport) {
		t.Fatalf("ExportRun(json) = %q, %v; want ExportJSON output", combined, err)
	}
	if _, err := service.ExportRun(context.Background(), first.Run.ID, "csv"); err == nil {
		t.Fatal("ExportRun(csv) succeeded; want format validation error")
	}
}

func containsSecret(value, secret string) bool {
	return secret != "" && len(value) >= len(secret) && stringContains(value, secret)
}
func stringContains(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
