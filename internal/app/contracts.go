package app

import (
	"context"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
)

// ConsoleService is the application-service seam exposed to a Wails binding
// (or another UI host). It contains operator workflows, not storage details.
type ConsoleService interface {
	ExportConfiguration(context.Context, string) (string, error)
	ImportConfiguration(context.Context, string, string) (ConfigurationImportResult, error)
	GetDashboard(context.Context) (Dashboard, error)
	ListTargets(context.Context) ([]domain.Target, error)
	ListCredentialProfiles(context.Context) ([]domain.CredentialProfile, error)
	ListHistory(context.Context) ([]report.HistoryRow, error)
	ListIssues(context.Context) ([]report.ActiveIssue, error)
	ListActivity(context.Context) ([]report.ActivityEvent, error)
	RecordActivity(context.Context, report.ActivityEvent) error
	ObserveTargetSSHFingerprint(context.Context, string) (string, error)
	ConfirmTargetSSHFingerprint(context.Context, string, string) (domain.Target, error)
	SaveTarget(context.Context, TargetInput) (domain.Target, []domain.ValidationError, error)
	DeleteTarget(context.Context, string) error
	SaveCredentialProfile(context.Context, CredentialProfileInput) (domain.CredentialProfile, []domain.ValidationError, error)
	DeleteCredentialProfile(context.Context, string) error
	TestConnection(context.Context, string) (domain.ConnectionResult, error)
	StartRun(context.Context, RunPlan, func(domain.ProgressEvent)) (domain.RunSnapshot, error)
	GetRun(context.Context, string) (domain.RunSnapshot, error)
	ExportJSON(context.Context, string) ([]byte, error)
	ExportHTML(context.Context, string) ([]byte, error)
	ExportRun(context.Context, string, string) (string, error)
}

type Dashboard struct {
	Configured      bool `json:"configured"`
	TargetCount     int  `json:"targetCount"`
	CredentialCount int  `json:"credentialCount"`
	ActiveRun       bool `json:"activeRun"`
}

type TargetInput struct {
	ID                  string
	Name                string
	CheckerKey          domain.CheckerKey
	Endpoint            string
	Configuration       map[string]string
	CredentialProfileID string
	Enabled             bool
	Transport           domain.TransportPolicy
}

type CredentialProfileInput struct {
	ID          string
	Name        string
	Kind        domain.CredentialProfileKind
	AccountHint string
	Username    string
	Password    string
	Token       string
	PrivateKey  string
}

type RunPlan struct {
	Scope      domain.RunScope
	TargetIDs  []string
	CheckerKey domain.CheckerKey
	Timeout    int64 // milliseconds; zero uses the service default
}

// ConnectionResult is kept in domain because it is part of the checker
// contract, but defined here for the foundation build until checker packages
// are introduced.
