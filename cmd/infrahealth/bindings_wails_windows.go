//go:build wails && windows && !mock

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/infrahealth/desktop/internal/app"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/report"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// InfraHealth is the small, typed host facade bound to the Wails runtime. The
// frontend keeps its own TypeScript seam; this facade translates browser-shaped
// inputs to the existing application-service contracts and never exposes the
// SQLite or checker implementations directly.
type InfraHealth struct {
	service *app.Service

	mu         sync.Mutex
	ctx        context.Context
	activeRun  string
	activeStop context.CancelFunc
}

func newInfraHealthBinding(service *app.Service) *InfraHealth {
	return &InfraHealth{service: service, ctx: context.Background()}
}

func (b *InfraHealth) startup(ctx context.Context) {
	b.mu.Lock()
	b.ctx = ctx
	b.mu.Unlock()
}

func (b *InfraHealth) hostContext() context.Context {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctx == nil {
		return context.Background()
	}
	return b.ctx
}

type TargetInput struct {
	ID                  string                 `json:"id,omitempty"`
	Name                string                 `json:"name"`
	CheckerKey          domain.CheckerKey      `json:"checkerKey"`
	Endpoint            string                 `json:"endpoint"`
	Configuration       map[string]string      `json:"configuration,omitempty"`
	CredentialProfileID string                 `json:"credentialProfileID,omitempty"`
	Enabled             bool                   `json:"enabled"`
	Transport           domain.TransportPolicy `json:"transport"`
}

type CredentialProfileInput struct {
	ID          string                       `json:"id,omitempty"`
	Name        string                       `json:"name"`
	Kind        domain.CredentialProfileKind `json:"kind"`
	AccountHint string                       `json:"accountHint,omitempty"`
	Username    string                       `json:"username,omitempty"`
	Password    string                       `json:"password,omitempty"`
	Token       string                       `json:"token,omitempty"`
	PrivateKey  string                       `json:"privateKey,omitempty"`
}

type RunPlanInput struct {
	Scope         domain.RunScope   `json:"scope"`
	TargetIDs     []string          `json:"targetIDs,omitempty"`
	CheckerKey    domain.CheckerKey `json:"checkerKey,omitempty"`
	TimeoutMillis int64             `json:"timeoutMillis,omitempty"`
}

type SaveTargetResponse struct {
	Target           domain.Target            `json:"target"`
	ValidationErrors []domain.ValidationError `json:"validationErrors,omitempty"`
}

type SaveCredentialProfileResponse struct {
	Profile          domain.CredentialProfile `json:"profile"`
	ValidationErrors []domain.ValidationError `json:"validationErrors,omitempty"`
}

type SaveRunExportResponse struct {
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
}

func (b *InfraHealth) GetDashboard() (app.Dashboard, error) {
	return b.service.GetDashboard(b.hostContext())
}

func (b *InfraHealth) ListTargets() ([]domain.Target, error) {
	return b.service.ListTargets(b.hostContext())
}

func (b *InfraHealth) ListCredentialProfiles() ([]domain.CredentialProfile, error) {
	return b.service.ListCredentialProfiles(b.hostContext())
}

func (b *InfraHealth) ListHistory() ([]report.HistoryRow, error) {
	return b.service.ListHistory(b.hostContext())
}

func (b *InfraHealth) ListResultDetails(refs []domain.ResultRef) ([]domain.Result, error) {
	return b.service.ListResultDetails(b.hostContext(), refs)
}

func (b *InfraHealth) ListIssues() ([]report.ActiveIssue, error) {
	return b.service.ListIssues(b.hostContext())
}

func (b *InfraHealth) ListActivity() ([]report.ActivityEvent, error) {
	return b.service.ListActivity(b.hostContext())
}

func (b *InfraHealth) ObserveTargetSSHFingerprint(targetID string) (string, error) {
	return b.service.ObserveTargetSSHFingerprint(b.hostContext(), targetID)
}

func (b *InfraHealth) ConfirmTargetSSHFingerprint(targetID, fingerprint string) (domain.Target, error) {
	return b.service.ConfirmTargetSSHFingerprint(b.hostContext(), targetID, fingerprint)
}

func (b *InfraHealth) SaveTarget(input TargetInput) (SaveTargetResponse, error) {
	target, validation, err := b.service.SaveTarget(b.hostContext(), app.TargetInput{
		ID: input.ID, Name: input.Name, CheckerKey: input.CheckerKey, Endpoint: input.Endpoint,
		Configuration: input.Configuration, CredentialProfileID: input.CredentialProfileID,
		Enabled: input.Enabled, Transport: input.Transport,
	})
	if err != nil {
		return SaveTargetResponse{}, err
	}
	return SaveTargetResponse{Target: target, ValidationErrors: validation}, nil
}

func (b *InfraHealth) DeleteTarget(targetID string) error {
	return b.service.DeleteTarget(b.hostContext(), targetID)
}

func (b *InfraHealth) SaveCredentialProfile(input CredentialProfileInput) (SaveCredentialProfileResponse, error) {
	profile, validation, err := b.service.SaveCredentialProfile(b.hostContext(), app.CredentialProfileInput{
		ID: input.ID, Name: input.Name, Kind: input.Kind, AccountHint: input.AccountHint,
		Username: input.Username, Password: input.Password, Token: input.Token, PrivateKey: input.PrivateKey,
	})
	if err != nil {
		return SaveCredentialProfileResponse{}, err
	}
	return SaveCredentialProfileResponse{Profile: profile, ValidationErrors: validation}, nil
}

func (b *InfraHealth) DeleteCredentialProfile(profileID string) error {
	return b.service.DeleteCredentialProfile(b.hostContext(), profileID)
}

func (b *InfraHealth) TestConnection(targetID string) (domain.ConnectionResult, error) {
	return b.service.TestConnection(b.hostContext(), targetID)
}

func (b *InfraHealth) StartRun(input RunPlanInput) (domain.RunSnapshot, error) {
	b.mu.Lock()
	if b.activeStop != nil {
		b.mu.Unlock()
		return domain.RunSnapshot{}, errors.New("a Morning Run is already active")
	}
	hostCtx := b.ctx
	if hostCtx == nil {
		hostCtx = context.Background()
	}
	runCtx, cancel := context.WithCancel(hostCtx)
	b.activeStop = cancel
	b.activeRun = ""
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		b.activeStop = nil
		b.activeRun = ""
		b.mu.Unlock()
		cancel()
	}()

	snapshot, err := b.service.StartRunForDisplay(runCtx, app.RunPlan{
		Scope: input.Scope, TargetIDs: input.TargetIDs, CheckerKey: input.CheckerKey, Timeout: input.TimeoutMillis,
	}, func(event domain.ProgressEvent) {
		runtime.EventsEmit(hostCtx, "infrahealth:progress", event)
	})
	if snapshot.Run.ID != "" {
		b.mu.Lock()
		b.activeRun = snapshot.Run.ID
		b.mu.Unlock()
	}
	return snapshot, err
}

func (b *InfraHealth) CancelRun(runID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.activeStop == nil {
		return nil
	}
	if strings.TrimSpace(runID) != "" && b.activeRun != "" && runID != b.activeRun {
		return fmt.Errorf("Morning Run %q is not the active run", runID)
	}
	b.activeStop()
	return nil
}

func (b *InfraHealth) GetRun(runID string) (domain.RunSnapshot, error) {
	return b.service.GetRun(b.hostContext(), runID)
}

func (b *InfraHealth) ExportRun(runID, format string) (string, error) {
	return b.service.ExportRun(b.hostContext(), runID, format)
}

func (b *InfraHealth) SaveConfigurationExport(password string) (SaveRunExportResponse, error) {
	content, err := b.service.ExportConfiguration(b.hostContext(), password)
	if err != nil {
		return SaveRunExportResponse{}, err
	}
	path, err := runtime.SaveFileDialog(b.hostContext(), runtime.SaveDialogOptions{Title: "ส่งออก Config ที่เข้ารหัส", DefaultFilename: "infrahealth-config.json", Filters: []runtime.FileFilter{{DisplayName: "Config (*.json)", Pattern: "*.json"}}, CanCreateDirectories: true})
	if err != nil {
		return SaveRunExportResponse{}, err
	}
	if strings.TrimSpace(path) == "" {
		return SaveRunExportResponse{Status: "cancelled"}, nil
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if err = os.WriteFile(path, []byte(content), 0600); err != nil {
		return SaveRunExportResponse{}, errors.New("cannot save configuration file")
	}
	return SaveRunExportResponse{Status: "saved", Path: path}, nil
}
func (b *InfraHealth) ImportConfiguration(content, password string) (app.ConfigurationImportResult, error) {
	return b.service.ImportConfiguration(b.hostContext(), content, password)
}

func (b *InfraHealth) SaveRunExport(runID, format string) (SaveRunExportResponse, error) {
	content, err := b.service.ExportRun(b.hostContext(), runID, format)
	if err != nil {
		return SaveRunExportResponse{}, err
	}
	extension := "json"
	contentType := "JSON"
	if strings.EqualFold(format, "html") {
		extension = "html"
		contentType = "HTML"
	}
	path, err := runtime.SaveFileDialog(b.hostContext(), runtime.SaveDialogOptions{
		Title:                "บันทึกรายงาน " + contentType,
		DefaultFilename:      "infrahealth-" + strings.TrimSpace(runID) + "." + extension,
		Filters:              []runtime.FileFilter{{DisplayName: contentType + " (*." + extension + ")", Pattern: "*." + extension}},
		CanCreateDirectories: true,
	})
	if err != nil {
		return SaveRunExportResponse{}, err
	}
	if strings.TrimSpace(path) == "" {
		return SaveRunExportResponse{Status: "cancelled"}, nil
	}
	if filepath.Ext(path) == "" {
		path += "." + extension
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return SaveRunExportResponse{}, fmt.Errorf("write exported report: %w", err)
	}
	return SaveRunExportResponse{Status: "saved", Path: path}, nil
}
