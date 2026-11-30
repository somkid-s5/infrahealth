package persistence

import (
	"context"
	"encoding/json"
	"github.com/infrahealth/desktop/internal/domain"
)

// Commit the whole validated package together; an invalid row never leaves
// partially imported targets or credential profiles behind.
func (s *Store) ImportConfiguration(ctx context.Context, targets []domain.Target, profiles []domain.CredentialProfile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range profiles {
		if _, err = tx.ExecContext(ctx, `INSERT INTO credential_profiles(id,name,kind,provider_ref,account_hint,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, p.ID, p.Name, p.Kind, p.ProviderRef, p.AccountHint, timestamp(p.CreatedAt), timestamp(p.UpdatedAt)); err != nil {
			return err
		}
	}
	for _, t := range targets {
		configuration, err := json.Marshal(t.Configuration)
		if err != nil {
			return err
		}
		transport := t.Transport
		transport.SSHFingerprint = ""
		policy, err := json.Marshal(transport)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO targets(id,name,checker_key,endpoint,configuration_json,credential_profile_id,enabled,transport_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.CheckerKey, t.Endpoint, string(configuration), t.CredentialProfileID, boolInt(t.Enabled), string(policy), timestamp(t.CreatedAt), timestamp(t.UpdatedAt)); err != nil {
			return err
		}
		if t.Transport.SSHFingerprint != "" {
			if _, err = tx.ExecContext(ctx, `INSERT INTO target_ssh_fingerprints(target_id,fingerprint,created_at,updated_at) VALUES(?,?,?,?)`, t.ID, t.Transport.SSHFingerprint, timestamp(t.CreatedAt), timestamp(t.UpdatedAt)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
