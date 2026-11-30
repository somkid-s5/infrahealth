package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
	"github.com/infrahealth/desktop/internal/report"
)

func (s *Service) SaveTarget(ctx context.Context, input TargetInput) (domain.Target, []domain.ValidationError, error) {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()

	target := domain.Target{ID: input.ID, Name: strings.TrimSpace(input.Name), CheckerKey: input.CheckerKey, Endpoint: strings.TrimSpace(input.Endpoint), Configuration: cloneStringMap(input.Configuration), CredentialProfileID: strings.TrimSpace(input.CredentialProfileID), Enabled: input.Enabled, Transport: input.Transport}
	if target.ID == "" {
		target.ID = domain.NewID("target")
	}
	if s.targetIsActive(target.ID) {
		return domain.Target{}, nil, errors.New("Target is participating in an active Morning Run")
	}
	if target.Transport == (domain.TransportPolicy{}) {
		target.Transport = domain.DefaultTransportPolicy()
	}
	automaticName := target.Name == ""
	if automaticName {
		target.Name = targetEndpointName(target.Endpoint)
	}
	validation := domain.ValidateTarget(target)
	if target.CheckerKey == domain.CheckerOracle {
		oracleReferenceErrors, err := s.normalizeOracleCredentialProfileReferences(ctx, &target)
		if err != nil {
			return domain.Target{}, nil, fmt.Errorf("validate Oracle Credential Profile references: %w", err)
		}
		validation = append(validation, oracleReferenceErrors...)
	}
	if data, err := json.Marshal(target.Configuration); err != nil {
		return domain.Target{}, nil, fmt.Errorf("validate Target configuration: %w", err)
	} else if redact.HasSensitiveKey(mustJSONValue(data)) {
		validation = append(validation, domain.ValidationError{Field: "configuration", Code: "secret_not_allowed", Message: "Secret values belong in a Credential Profile"})
	}
	if target.CredentialProfileID != "" {
		if _, err := s.store.GetCredentialProfile(ctx, target.CredentialProfileID); err != nil {
			validation = append(validation, domain.ValidationError{Field: "credentialProfileID", Code: "not_found", Message: "Credential Profile does not exist"})
		}
	}
	if checker, ok := s.checkers[target.CheckerKey]; ok {
		validation = append(validation, checker.Validate(target)...)
	}
	if len(validation) > 0 {
		return target, validation, nil
	}
	if automaticName {
		target.Name = resolveTargetName(ctx, target.Endpoint, net.DefaultResolver.LookupAddr)
	}
	if input.ID != "" {
		previous, err := s.store.GetTarget(ctx, input.ID)
		if err != nil {
			return domain.Target{}, nil, err
		}
		target.CreatedAt = previous.CreatedAt
	}
	now := s.now()
	if target.CreatedAt.IsZero() {
		target.CreatedAt = now
	}
	target.UpdatedAt = now
	if err := s.store.SaveTarget(ctx, target); err != nil {
		return domain.Target{}, nil, err
	}
	s.mu.Lock()
	delete(s.pendingFingerprints, target.ID)
	s.mu.Unlock()
	s.recordActivity(report.ActivityEvent{Kind: "target.saved", Title: "Target saved", Detail: target.Name, TargetID: target.ID, At: now})
	return target, nil, nil
}

func (s *Service) DeleteTarget(ctx context.Context, id string) error {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()

	if strings.TrimSpace(id) == "" {
		return errors.New("Target ID is required")
	}
	s.mu.Lock()
	_, active := s.active[id]
	s.mu.Unlock()
	if active {
		return errors.New("Target is participating in an active Morning Run")
	}
	if err := s.store.DeleteTarget(ctx, id); err != nil {
		return err
	}
	s.recordActivity(report.ActivityEvent{Kind: "target.deleted", Title: "Target deleted", TargetID: id, At: s.now()})
	return nil
}
