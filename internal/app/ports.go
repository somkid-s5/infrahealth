package app

import (
	"context"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
)

// StateStore is the high-level application seam. The concrete persistence
// package can be replaced by a deterministic fake in service tests.
type StateStore interface {
	ListTargets(context.Context) ([]domain.Target, error)
	GetTarget(context.Context, string) (domain.Target, error)
	SaveTarget(context.Context, domain.Target) error
	GetTargetSSHFingerprint(context.Context, string) (string, error)
	SaveTargetSSHFingerprint(context.Context, string, string) error
	DeleteTarget(context.Context, string) error
	ListCredentialProfiles(context.Context) ([]domain.CredentialProfile, error)
	GetCredentialProfile(context.Context, string) (domain.CredentialProfile, error)
	SaveCredentialProfile(context.Context, domain.CredentialProfile) error
	DeleteCredentialProfile(context.Context, string) error
	CreateRun(context.Context, domain.Run, []domain.Target) error
	MarkRunRunning(context.Context, string) error
	FinalizeRun(context.Context, string, domain.RunState, []domain.Result, time.Time) error
	GetRun(context.Context, string) (domain.RunSnapshot, error)
	RecoverActiveRuns(context.Context, time.Time) error
	ApplyRetention(context.Context, time.Time) error
	Dashboard(context.Context) (targetCount int, credentialCount int, activeRun bool, err error)
}

type WorkerClient interface {
	Run(context.Context, domain.WorkerRequest, func(domain.ProgressEvent)) (domain.Result, error)
}

// SSHFingerprintProber observes a remote host key without accepting it as a
// trust decision. The application presents the observed value to the operator
// and persists it only after an explicit confirmation.
type SSHFingerprintProber interface {
	Probe(context.Context, domain.Target) (string, error)
}

type ServiceOptions struct {
	Store            StateStore
	Credentials      credential.Provider
	Workers          WorkerClient
	FingerprintProbe SSHFingerprintProber
	Checkers         map[domain.CheckerKey]domain.Checker
	Now              func() time.Time
	DefaultTimeout   time.Duration
}
