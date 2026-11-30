package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
	"io"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

const ConfigurationFileLimit = 4 << 20

type ConfigurationProfile struct {
	Key         string                       `json:"key"`
	Name        string                       `json:"name"`
	Kind        domain.CredentialProfileKind `json:"kind"`
	AccountHint string                       `json:"accountHint,omitempty"`
	Material    *credential.Material         `json:"material,omitempty"`
}
type ConfigurationTarget struct {
	Name          string                 `json:"name"`
	CheckerKey    domain.CheckerKey      `json:"checkerKey"`
	Endpoint      string                 `json:"endpoint"`
	Configuration map[string]string      `json:"configuration"`
	CredentialKey string                 `json:"credentialKey,omitempty"`
	Enabled       bool                   `json:"enabled"`
	Transport     domain.TransportPolicy `json:"transport"`
}
type ConfigurationBundle struct {
	Format   string                 `json:"format"`
	Version  int                    `json:"version"`
	Profiles []ConfigurationProfile `json:"profiles"`
	Targets  []ConfigurationTarget  `json:"targets"`
}
type ConfigurationImportResult struct {
	TargetsAdded               int `json:"targetsAdded"`
	TargetsSkipped             int `json:"targetsSkipped"`
	ProfilesAdded              int `json:"profilesAdded"`
	ProfilesNeedingCredentials int `json:"profilesNeedingCredentials"`
}
type configurationImporter interface {
	ImportConfiguration(context.Context, []domain.Target, []domain.CredentialProfile) error
}

func (s *Service) ExportConfiguration(ctx context.Context, password string) (string, error) {
	if utf8.RuneCountInString(password) < 8 || len(password) > 1024 {
		return "", errors.New("export password must contain at least 8 characters")
	}
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	targets, err := s.store.ListTargets(ctx)
	if err != nil {
		return "", err
	}
	profiles, err := s.store.ListCredentialProfiles(ctx)
	if err != nil {
		return "", err
	}
	bundle := ConfigurationBundle{Format: "infrahealth-configuration", Version: 1, Profiles: []ConfigurationProfile{}, Targets: []ConfigurationTarget{}}
	for _, p := range profiles {
		material, e := s.credentials.Get(ctx, p.ProviderRef)
		if e != nil {
			return "", errors.New("a credential profile is unavailable; supply its credentials before exporting")
		}
		bundle.Profiles = append(bundle.Profiles, ConfigurationProfile{Key: p.ID, Name: p.Name, Kind: p.Kind, AccountHint: p.AccountHint, Material: &material})
	}
	for _, t := range targets {
		if domain.RetiredWebLogic(t) || !t.CheckerKey.Valid() {
			continue
		}
		bundle.Targets = append(bundle.Targets, ConfigurationTarget{Name: t.Name, CheckerKey: t.CheckerKey, Endpoint: t.Endpoint, Configuration: t.Configuration, CredentialKey: t.CredentialProfileID, Enabled: t.Enabled, Transport: t.Transport})
	}
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return "", err
	}
	defer func() {
		for i := range data {
			data[i] = 0
		}
	}()
	if len(data) > ConfigurationFileLimit {
		return "", errors.New("configuration exceeds file size limit")
	}
	return encryptConfiguration(data, password)
}

func (s *Service) ImportConfiguration(ctx context.Context, content, password string) (ConfigurationImportResult, error) {
	result := ConfigurationImportResult{}
	if len(content) > ConfigurationFileLimit {
		return result, errors.New("configuration exceeds file size limit")
	}
	plain, err := decryptConfiguration(content, password)
	if err != nil {
		return result, err
	}
	defer func() {
		for i := range plain {
			plain[i] = 0
		}
	}()
	var bundle ConfigurationBundle
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bundle); err != nil {
		return result, errors.New("invalid configuration file")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, errors.New("configuration must contain one JSON document")
	}
	if bundle.Format != "infrahealth-configuration" || bundle.Version != 1 || len(bundle.Targets) == 0 || len(bundle.Targets) > 1000 || len(bundle.Profiles) > 1000 {
		return result, errors.New("unsupported or empty configuration file")
	}
	// Accept configuration exports from the earlier public preview.
	legacyServiceKey := domain.CheckerKey(string([]byte{116, 114, 100, 45, 97, 112, 105}))
	for i := range bundle.Targets {
		if bundle.Targets[i].CheckerKey == legacyServiceKey {
			bundle.Targets[i].CheckerKey = domain.CheckerServiceChecks
		}
	}
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	s.mu.Lock()
	reserved := len(s.active) > 0
	s.mu.Unlock()
	if reserved {
		return result, errors.New("stop the active run before importing configuration")
	}
	_, _, active, err := s.store.Dashboard(ctx)
	if err != nil {
		return result, err
	}
	if active {
		return result, errors.New("stop the active run before importing configuration")
	}
	existingTargets, err := s.store.ListTargets(ctx)
	if err != nil {
		return result, err
	}
	existingProfiles, err := s.store.ListCredentialProfiles(ctx)
	if err != nil {
		return result, err
	}
	materials := map[string]credential.Material{}
	profileIDs := map[string]string{}
	newProfiles := []domain.CredentialProfile{}
	now := s.now()
	for _, p := range bundle.Profiles {
		if p.Key == "" || profileIDs[p.Key] != "" || strings.TrimSpace(p.Name) == "" || !p.Kind.Valid() {
			return result, errors.New("invalid or duplicate credential profile")
		}
		var matched *domain.CredentialProfile
		for i := range existingProfiles {
			if existingProfiles[i].Name == p.Name && existingProfiles[i].Kind == p.Kind {
				matched = &existingProfiles[i]
				break
			}
		}
		if p.Material == nil {
			return result, errors.New("credential material is missing")
		}
		input := CredentialProfileInput{Username: p.Material.Username, Password: p.Material.Password, Token: p.Material.Token, PrivateKey: p.Material.PrivateKey}
		if len(validateCredentialMaterial(p.Kind, input)) > 0 {
			return result, errors.New("credential material is invalid")
		}
		if matched != nil {
			current, e := s.credentials.Get(ctx, matched.ProviderRef)
			if e != nil || !reflect.DeepEqual(current, *p.Material) {
				return result, errors.New("credential profile conflicts with existing credentials")
			}
			profileIDs[p.Key] = matched.ID
			continue
		}
		profile := domain.CredentialProfile{ID: domain.NewID("profile"), ProviderRef: domain.NewID("credential"), Name: p.Name, Kind: p.Kind, AccountHint: p.AccountHint, CreatedAt: now, UpdatedAt: now}
		materials[profile.ProviderRef] = *p.Material
		profileIDs[p.Key] = profile.ID
		newProfiles = append(newProfiles, profile)
		existingProfiles = append(existingProfiles, profile)
	}
	newTargets := []domain.Target{}
	for index, item := range bundle.Targets {
		target := domain.Target{ID: domain.NewID("target"), Name: item.Name, CheckerKey: item.CheckerKey, Endpoint: item.Endpoint, Configuration: cloneStringMap(item.Configuration), Enabled: item.Enabled, Transport: item.Transport, CreatedAt: now, UpdatedAt: now}
		if item.CredentialKey != "" {
			if profileIDs[item.CredentialKey] == "" {
				return result, errors.New("target references a missing credential profile")
			}
			target.CredentialProfileID = profileIDs[item.CredentialKey]
		}
		for _, key := range []string{"sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"} {
			if ref := target.Configuration[key]; ref != "" {
				if profileIDs[ref] == "" {
					return result, errors.New("SSH credential profile reference is missing")
				}
				target.Configuration[key] = profileIDs[ref]
			}
		}
		encoded, _ := json.Marshal(target.Configuration)
		var value any
		_ = json.Unmarshal(encoded, &value)
		if redact.HasSensitiveKey(value) {
			return result, errors.New("plaintext secrets are not allowed in configuration")
		}
		validation := domain.ValidateTarget(target)
		if checker, ok := s.checkers[target.CheckerKey]; ok {
			validation = append(validation, checker.Validate(target)...)
		} else {
			return result, errors.New("configuration contains an unavailable checker")
		}
		if target.Transport.SSHFingerprint != "" {
			pin, e := domain.NormalizeSSHFingerprint(target.Transport.SSHFingerprint)
			if e != nil {
				return result, e
			}
			target.Transport.SSHFingerprint = pin
		}
		if len(validation) > 0 {
			return result, fmt.Errorf("target %d has invalid configuration: %s", index+1, validation[0].Message)
		}
		skip := false
		for _, old := range existingTargets {
			if old.Name == target.Name && old.CheckerKey == target.CheckerKey && old.Endpoint == target.Endpoint {
				if !reflect.DeepEqual(old.Configuration, target.Configuration) || old.CredentialProfileID != target.CredentialProfileID || old.Transport != target.Transport || old.Enabled != target.Enabled {
					return result, fmt.Errorf("target %d conflicts with existing configuration", index+1)
				}
				skip = true
				break
			}
		}
		if skip {
			result.TargetsSkipped++
			continue
		}
		newTargets = append(newTargets, target)
		existingTargets = append(existingTargets, target)
	}
	writer, ok := s.store.(configurationImporter)
	if !ok {
		return result, errors.New("atomic configuration import is unavailable")
	}
	created := []string{}
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, ref := range created {
				_ = s.credentials.Delete(cleanup, ref)
			}
		}
	}()
	for ref, material := range materials {
		created = append(created, ref)
		if err := s.credentials.Put(ctx, ref, material); err != nil {
			return ConfigurationImportResult{}, errors.New("cannot save imported credentials")
		}
	}
	if err := writer.ImportConfiguration(ctx, newTargets, newProfiles); err != nil {
		return ConfigurationImportResult{}, err
	}
	committed = true
	result.TargetsAdded = len(newTargets)
	result.ProfilesAdded = len(newProfiles)
	result.ProfilesNeedingCredentials = 0
	return result, nil
}
