package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

type Service struct {
	store            StateStore
	credentials      credential.Provider
	workers          WorkerClient
	fingerprintProbe SSHFingerprintProber
	checkers         map[domain.CheckerKey]domain.Checker
	reports          *report.Service
	now              func() time.Time
	defaultTimeout   time.Duration

	configurationMu     sync.Mutex
	mu                  sync.Mutex
	active              map[string]string
	pendingFingerprints map[string]pendingFingerprint
}

type pendingFingerprint struct {
	fingerprint string
	endpoint    string
	checkerKey  domain.CheckerKey
	updatedAt   time.Time
}

var (
	errFingerprintProbeUnavailable     = errors.New("SSH fingerprint observation is unavailable")
	errFingerprintConfirmationRequired = errors.New("SSH fingerprint must be observed and explicitly confirmed before it can be pinned")
	errFingerprintObservationStale     = errors.New("SSH fingerprint observation is stale; observe the current Target again")
)

type credentialedChecker interface {
	TestConnectionWithCredentials(context.Context, domain.Target, credential.Material) domain.ConnectionResult
}

func NewService(options ServiceOptions) (*Service, error) {
	if options.Store == nil {
		return nil, errors.New("application StateStore is required")
	}
	if options.Credentials == nil {
		options.Credentials = credential.NewMemoryProvider()
	}
	if options.Now == nil {
		options.Now = func() time.Time { return time.Now().UTC() }
	}
	if options.DefaultTimeout <= 0 {
		options.DefaultTimeout = 30 * time.Second
	}
	checkers := make(map[domain.CheckerKey]domain.Checker, len(options.Checkers))
	for key, checker := range options.Checkers {
		checkers[key] = checker
	}
	reports := report.NewService(newReportStoreAdapter(options.Store), report.WithClock(options.Now))
	return &Service{
		store:               options.Store,
		credentials:         options.Credentials,
		workers:             options.Workers,
		fingerprintProbe:    options.FingerprintProbe,
		checkers:            checkers,
		reports:             reports,
		now:                 options.Now,
		defaultTimeout:      options.DefaultTimeout,
		active:              make(map[string]string),
		pendingFingerprints: make(map[string]pendingFingerprint),
	}, nil
}

func (s *Service) Bootstrap(ctx context.Context) error {
	return s.store.RecoverActiveRuns(ctx, s.now())
}

func (s *Service) GetDashboard(ctx context.Context) (Dashboard, error) {
	_, credentials, active, err := s.store.Dashboard(ctx)
	if err != nil {
		return Dashboard{}, err
	}
	targets, err := s.ListTargets(ctx)
	return Dashboard{Configured: len(targets) > 0 || credentials > 0, TargetCount: len(targets), CredentialCount: credentials, ActiveRun: active}, err
}

func (s *Service) ListTargets(ctx context.Context) ([]domain.Target, error) {
	targets, err := s.store.ListTargets(ctx)
	if err != nil {
		return nil, err
	}
	active := targets[:0]
	for _, target := range targets {
		if !domain.RetiredWebLogic(target) && target.CheckerKey.Valid() {
			active = append(active, target)
		}
	}
	return active, nil
}

func (s *Service) ListCredentialProfiles(ctx context.Context) ([]domain.CredentialProfile, error) {
	return s.store.ListCredentialProfiles(ctx)
}

// ObserveTargetSSHFingerprint performs a host-key-only SSH handshake for a
// native SSH/SFTP Target. It never sends Credential Profile material, opens a
// remote channel, or persists the observed key. The value is held in memory
// until ConfirmTargetSSHFingerprint is called explicitly by the application
// UI.
func (s *Service) ObserveTargetSSHFingerprint(ctx context.Context, targetID string) (string, error) {
	if s.fingerprintProbe == nil {
		return "", errFingerprintProbeUnavailable
	}
	target, err := s.store.GetTarget(ctx, strings.TrimSpace(targetID))
	if err != nil {
		return "", err
	}
	fingerprint, err := s.fingerprintProbe.Probe(ctx, target)
	if err != nil {
		return "", err
	}
	fingerprint, err = domain.NormalizeSSHFingerprint(fingerprint)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.pendingFingerprints[target.ID] = pendingFingerprint{fingerprint: fingerprint, endpoint: target.Endpoint, checkerKey: target.CheckerKey, updatedAt: target.UpdatedAt}
	s.mu.Unlock()
	return fingerprint, nil
}

// ConfirmTargetSSHFingerprint persists only the exact fingerprint returned by
// the most recent observation for the unchanged Target. A caller cannot pin a
// manually supplied value without first obtaining it from the application-side
// observation flow.
func (s *Service) ConfirmTargetSSHFingerprint(ctx context.Context, targetID, fingerprint string) (domain.Target, error) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	if s.targetIsActive(targetID) {
		return domain.Target{}, errors.New("Target is participating in an active Morning Run")
	}
	targetID = strings.TrimSpace(targetID)
	target, err := s.store.GetTarget(ctx, targetID)
	if err != nil {
		return domain.Target{}, err
	}
	fingerprint, err = domain.NormalizeSSHFingerprint(fingerprint)
	if err != nil {
		return domain.Target{}, err
	}
	s.mu.Lock()
	pending, found := s.pendingFingerprints[targetID]
	s.mu.Unlock()
	if !found || !domain.SSHFingerprintsEqual(pending.fingerprint, fingerprint) {
		return domain.Target{}, errFingerprintConfirmationRequired
	}
	if pending.endpoint != target.Endpoint || pending.checkerKey != target.CheckerKey || !pending.updatedAt.Equal(target.UpdatedAt) {
		return domain.Target{}, errFingerprintObservationStale
	}
	if err := s.store.SaveTargetSSHFingerprint(ctx, targetID, fingerprint); err != nil {
		return domain.Target{}, err
	}
	s.mu.Lock()
	delete(s.pendingFingerprints, targetID)
	s.mu.Unlock()
	return s.store.GetTarget(ctx, targetID)
}
