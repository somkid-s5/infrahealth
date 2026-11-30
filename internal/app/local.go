package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/infrahealth/desktop/internal/checkerbridge"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/persistence"
	"github.com/infrahealth/desktop/internal/runner"
)

// DefaultDatabasePath follows the per-user local application-data decision.
// No legacy workspace paths are inspected or imported.
func DefaultDatabasePath() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "InfraHealthPublic", "infra-health.db"), nil
}

func NewLocalService(ctx context.Context, databasePath string, executable string) (*Service, *persistence.Store, error) {
	if err := os.MkdirAll(filepath.Dir(databasePath), 0o700); err != nil {
		return nil, nil, err
	}
	store, err := persistence.OpenExclusive(ctx, databasePath)
	if err != nil {
		return nil, nil, err
	}
	workers := runner.New(executable)
	credentials := credential.NewDefaultProvider()
	checkers := checkerbridge.FeatureCheckers(credentials)
	checkers[domain.CheckerDeterministic] = DeterministicChecker{}
	service, err := NewService(ServiceOptions{Store: store, Credentials: credentials, Workers: workers, FingerprintProbe: checkerbridge.NewSSHFingerprintProbe(), Checkers: checkers})
	if err != nil {
		_ = store.Close()
		return nil, nil, err
	}
	if err := service.Bootstrap(ctx); err != nil {
		_ = store.Close()
		return nil, nil, err
	}
	return service, store, nil
}
