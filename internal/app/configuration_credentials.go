package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
	"github.com/infrahealth/desktop/internal/report"
)

func (s *Service) SaveCredentialProfile(ctx context.Context, input CredentialProfileInput) (domain.CredentialProfile, []domain.ValidationError, error) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()

	profile := domain.CredentialProfile{ID: input.ID, Name: strings.TrimSpace(input.Name), Kind: domain.CredentialProfileKind(strings.TrimSpace(string(input.Kind))), AccountHint: redact.RedactString(strings.TrimSpace(input.AccountHint))}
	validation := make([]domain.ValidationError, 0, 3)
	var previous domain.CredentialProfile
	if input.ID != "" {
		loaded, err := s.store.GetCredentialProfile(ctx, input.ID)
		if err != nil {
			return domain.CredentialProfile{}, nil, err
		}
		previous = loaded
		usedByActiveTarget, err := s.credentialProfileHasActiveTarget(ctx, previous)
		if err != nil {
			return domain.CredentialProfile{}, nil, fmt.Errorf("check active Credential Profile references: %w", err)
		}
		if usedByActiveTarget {
			return domain.CredentialProfile{}, nil, errors.New("Credential Profile is used by an active Morning Run")
		}
	}
	if profile.Name == "" {
		validation = append(validation, domain.ValidationError{Field: "name", Code: "required", Message: "Credential Profile name is required"})
	}
	if profile.Kind == "" {
		validation = append(validation, domain.ValidationError{Field: "kind", Code: "required", Message: "Credential Profile kind is required"})
	} else if !domain.CredentialProfileKind(profile.Kind).Valid() {
		validation = append(validation, domain.ValidationError{Field: "kind", Code: "unsupported", Message: "Credential Profile kind is not supported"})
	}
	// A blank secret is allowed when editing the existing kind: the provider
	// keeps the previously stored material. Switching kind, however, must
	// provide the material required by the new backend before it can be saved.
	if len(validation) == 0 && (input.ID == "" || previous.Kind != profile.Kind) {
		validation = append(validation, validateCredentialMaterial(domain.CredentialProfileKind(profile.Kind), input)...)
	}
	if len(validation) > 0 {
		return profile, validation, nil
	}
	if profile.ID == "" {
		profile.ID = domain.NewID("profile")
		profile.ProviderRef = domain.NewID("credential")
	} else {
		profile.ProviderRef = previous.ProviderRef
		profile.CreatedAt = previous.CreatedAt
	}
	replacement := credential.Material{Username: input.Username, Password: input.Password, Token: input.Token, PrivateKey: input.PrivateKey}
	material := replacement
	var previousMaterial credential.Material
	previousMaterialFound := false
	if input.ID != "" {
		// Edit forms intentionally do not read secrets back from the provider.
		// Merge a partial replacement with the existing material so changing a
		// username or one secret cannot silently erase the other secret fields.
		loaded, materialErr := s.credentials.Get(ctx, profile.ProviderRef)
		if materialErr != nil && !errors.Is(materialErr, credential.ErrNotFound) {
			return domain.CredentialProfile{}, nil, fmt.Errorf("read existing Credential Profile material: %w", materialErr)
		}
		if materialErr == nil {
			previousMaterial = loaded
			previousMaterialFound = true
			material = mergeCredentialMaterial(loaded, replacement)
		} else if replacement.Empty() || len(validateCredentialMaterial(profile.Kind, input)) > 0 {
			return profile, validateCredentialMaterial(profile.Kind, input), nil
		}
	}
	materialWritten := input.ID == "" || !replacement.Empty()
	if materialWritten {
		if err := s.credentials.Put(ctx, profile.ProviderRef, material); err != nil {
			return domain.CredentialProfile{}, nil, fmt.Errorf("store Credential Profile material: %w", err)
		}
	}
	now := s.now()
	if profile.CreatedAt.IsZero() {
		profile.CreatedAt = now
	}
	profile.UpdatedAt = now
	if err := s.store.SaveCredentialProfile(ctx, profile); err != nil {
		if materialWritten {
			if rollbackErr := s.restoreCredentialMaterial(profile.ProviderRef, previousMaterial, previousMaterialFound); rollbackErr != nil {
				return domain.CredentialProfile{}, nil, errors.Join(err, fmt.Errorf("restore Credential Profile material after failed save: %w", rollbackErr))
			}
		}
		return domain.CredentialProfile{}, nil, err
	}
	s.recordActivity(report.ActivityEvent{Kind: "credential-profile.saved", Title: "Credential Profile saved", Detail: profile.Name, At: now})
	return profile, nil, nil
}

func validateCredentialMaterial(kind domain.CredentialProfileKind, input CredentialProfileInput) []domain.ValidationError {
	validation := make([]domain.ValidationError, 0, 2)
	if strings.TrimSpace(input.Username) == "" {
		validation = append(validation, domain.ValidationError{Field: "username", Code: "required", Message: "Credential username is required"})
	}
	switch kind {
	case domain.CredentialKindWindows:
		if strings.TrimSpace(input.Password) == "" {
			validation = append(validation, domain.ValidationError{Field: "password", Code: "required", Message: "Password is required for Windows Credential Manager"})
		}
	case domain.CredentialKindSSH:
		if strings.TrimSpace(input.PrivateKey) == "" {
			validation = append(validation, domain.ValidationError{Field: "privateKey", Code: "required", Message: "Private key is required for SSH key credentials"})
		}
	case domain.CredentialKindSecret:
		if strings.TrimSpace(input.Password) == "" && strings.TrimSpace(input.Token) == "" {
			validation = append(validation, domain.ValidationError{Field: "password", Code: "required_one_of", Message: "Password or token is required for SecretStore"})
		}
	}
	return validation
}

func mergeCredentialMaterial(previous, replacement credential.Material) credential.Material {
	merged := previous
	if replacement.Username != "" {
		merged.Username = replacement.Username
	}
	if replacement.Password != "" {
		merged.Password = replacement.Password
	}
	if replacement.Token != "" {
		merged.Token = replacement.Token
	}
	if replacement.PrivateKey != "" {
		merged.PrivateKey = replacement.PrivateKey
	}
	return merged
}

func (s *Service) DeleteCredentialProfile(ctx context.Context, id string) error {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()

	profile, err := s.store.GetCredentialProfile(ctx, id)
	if err != nil {
		return err
	}
	targets, err := s.store.ListTargets(ctx)
	if err != nil {
		return fmt.Errorf("check Credential Profile references: %w", err)
	}
	for _, target := range targets {
		if targetReferencesCredentialProfile(target, profile) {
			return fmt.Errorf("credential profile is referenced by Target %q", target.Name)
		}
	}
	material, materialErr := s.credentials.Get(ctx, profile.ProviderRef)
	if materialErr != nil && !errors.Is(materialErr, credential.ErrNotFound) {
		return fmt.Errorf("read Credential Profile material before delete: %w", materialErr)
	}
	if err := s.credentials.Delete(ctx, profile.ProviderRef); err != nil && !errors.Is(err, credential.ErrNotFound) {
		return fmt.Errorf("delete Credential Profile material: %w", err)
	}
	if err := s.store.DeleteCredentialProfile(ctx, id); err != nil {
		if materialErr == nil {
			if restoreErr := s.restoreCredentialMaterial(profile.ProviderRef, material, true); restoreErr != nil {
				return errors.Join(err, fmt.Errorf("restore Credential Profile material after failed delete: %w", restoreErr))
			}
		}
		return err
	}
	s.recordActivity(report.ActivityEvent{Kind: "credential-profile.deleted", Title: "Credential Profile deleted", Detail: profile.Name, At: s.now()})
	return nil
}

func (s *Service) restoreCredentialMaterial(reference string, material credential.Material, existed bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if existed {
		return s.credentials.Put(ctx, reference, material)
	}
	if err := s.credentials.Delete(ctx, reference); err != nil && !errors.Is(err, credential.ErrNotFound) {
		return err
	}
	return nil
}

func (s *Service) normalizeOracleCredentialProfileReferences(ctx context.Context, target *domain.Target) ([]domain.ValidationError, error) {
	const field = "configuration.sshCredentialProfileID"
	keys := []string{"sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"}
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := strings.TrimSpace(target.Configuration[key]); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return nil, nil
	}
	profiles, err := s.store.ListCredentialProfiles(ctx)
	if err != nil {
		return nil, err
	}
	selectedID := ""
	validation := make([]domain.ValidationError, 0, 1)
	for _, value := range values {
		var matched *domain.CredentialProfile
		ambiguous := false
		for index := range profiles {
			if profiles[index].ID == value || profiles[index].ProviderRef == value {
				if matched != nil && matched.ID != profiles[index].ID {
					ambiguous = true
					break
				}
				matched = &profiles[index]
			}
		}
		if ambiguous {
			validation = append(validation, domain.ValidationError{Field: field, Code: "ambiguous_reference", Message: "SSH Credential Profile reference is ambiguous"})
			continue
		}
		if matched == nil {
			validation = append(validation, domain.ValidationError{Field: field, Code: "not_found", Message: "SSH Credential Profile does not exist"})
			continue
		}
		if selectedID != "" && selectedID != matched.ID {
			validation = append(validation, domain.ValidationError{Field: field, Code: "conflicting_references", Message: "Oracle Target has conflicting SSH Credential Profile references"})
			continue
		}
		selectedID = matched.ID
	}
	for _, key := range keys {
		delete(target.Configuration, key)
	}
	if selectedID != "" {
		target.Configuration["sshCredentialProfileID"] = selectedID
	}
	return validation, nil
}

func (s *Service) credentialProfileHasActiveTarget(ctx context.Context, profile domain.CredentialProfile) (bool, error) {
	targets, err := s.store.ListTargets(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, target := range targets {
		if _, active := s.active[target.ID]; active && targetReferencesCredentialProfile(target, profile) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) targetIsActive(targetID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, active := s.active[strings.TrimSpace(targetID)]
	return active
}

func targetReferencesCredentialProfile(target domain.Target, profile domain.CredentialProfile) bool {
	if strings.TrimSpace(target.CredentialProfileID) == profile.ID {
		return true
	}
	if target.CheckerKey != domain.CheckerOracle {
		return false
	}
	for _, key := range []string{"sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"} {
		reference := strings.TrimSpace(target.Configuration[key])
		if reference == profile.ID || (profile.ProviderRef != "" && reference == profile.ProviderRef) {
			return true
		}
	}
	return false
}
