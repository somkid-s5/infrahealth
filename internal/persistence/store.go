// Package persistence owns the single UI-process SQLite writer. Workers do
// not receive a database handle and cannot call this package through the
// worker protocol.
package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/redact"
	"github.com/infrahealth/desktop/internal/report"
	"github.com/infrahealth/desktop/internal/security"
	"github.com/infrahealth/desktop/migrations"
)

var (
	ErrNotFound                = errors.New("record not found")
	ErrImmutable               = errors.New("completed Run Snapshot is immutable")
	ErrActiveRun               = errors.New("run is already active")
	ErrTargetFingerprintPinned = errors.New("Target already has a different SSH fingerprint pin")
	ErrDatabaseInUse           = errors.New("the local database is already open; close the other Infra Health window before trying again")
)

type Store struct {
	db           *sql.DB
	mu           sync.Mutex
	instanceLock io.Closer
	closeOnce    sync.Once
	closeErr     error
}

const targetSelect = `SELECT t.id, t.name, t.checker_key, t.endpoint, t.configuration_json, t.credential_profile_id, t.enabled, t.transport_json, t.created_at, t.updated_at,
COALESCE((SELECT fingerprint FROM target_ssh_fingerprints WHERE target_id = t.id), '')
FROM targets AS t`

// Open creates the local store and applies embedded migrations. It accepts a
// normal SQLite path or :memory: for deterministic tests.
func Open(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("SQLite path is required")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store := &Store{db: db}
	if err := store.configure(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// NewForDB is useful for integration tests that need to control the SQLite
// connection or use a shared in-memory database.
func NewForDB(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		s.closeErr = s.db.Close()
		if s.instanceLock != nil {
			s.closeErr = errors.Join(s.closeErr, s.instanceLock.Close())
		}
	})
	return s.closeErr
}

func (s *Store) configure(ctx context.Context) error {
	for _, statement := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA busy_timeout = 5000",
	} {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("configure SQLite: %s: %w", statement, err)
		}
	}
	return s.Migrate(ctx)
}

func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}
	type migration struct {
		version int
		name    string
	}
	items := make([]migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		prefix := strings.SplitN(entry.Name(), "_", 2)[0]
		version, parseErr := strconv.Atoi(prefix)
		if parseErr != nil {
			return fmt.Errorf("invalid migration filename %q: %w", entry.Name(), parseErr)
		}
		items = append(items, migration{version: version, name: entry.Name()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].version < items[j].version })

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		var applied int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM schema_migrations WHERE version = ?", item.version).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %d: %w", item.version, err)
		}
		if applied > 0 {
			continue
		}
		script, err := fs.ReadFile(migrations.FS, item.name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", item.name, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", item.version, err)
		}
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", item.name, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)", item.version, item.name, timestamp(time.Now())); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", item.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", item.name, err)
		}
	}
	return nil
}

func (s *Store) ListTargets(ctx context.Context) ([]domain.Target, error) {
	rows, err := s.db.QueryContext(ctx, targetSelect+` ORDER BY t.name, t.id`)
	if err != nil {
		return nil, fmt.Errorf("list Targets: %w", err)
	}
	defer rows.Close()
	result := make([]domain.Target, 0)
	for rows.Next() {
		target, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Targets: %w", err)
	}
	return result, nil
}

func (s *Store) GetTarget(ctx context.Context, id string) (domain.Target, error) {
	row := s.db.QueryRowContext(ctx, targetSelect+` WHERE t.id = ?`, id)
	target, err := scanTarget(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Target{}, ErrNotFound
	}
	return target, err
}

func (s *Store) SaveTarget(ctx context.Context, target domain.Target) error {
	if target.ID == "" {
		return errors.New("Target ID is required")
	}
	persistedConfiguration := cloneStringMap(target.Configuration)
	stripUnapprovedSSHFingerprintConfiguration(persistedConfiguration)
	configuration, err := safeJSON(persistedConfiguration)
	if err != nil {
		return fmt.Errorf("encode Target configuration: %w", err)
	}
	// SSHFingerprint is trust state, not editable Target configuration. It is
	// persisted through SaveTargetSSHFingerprint after an application-side
	// observation/approval flow and is deliberately removed from transport_json.
	persistedTransport := target.Transport
	persistedTransport.SSHFingerprint = ""
	transport, err := safeJSON(persistedTransport)
	if err != nil {
		return fmt.Errorf("encode Target transport: %w", err)
	}
	if target.CreatedAt.IsZero() {
		target.CreatedAt = time.Now().UTC()
	}
	if target.UpdatedAt.IsZero() {
		target.UpdatedAt = target.CreatedAt
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save Target: %w", err)
	}
	defer tx.Rollback()
	var previousEndpoint, previousChecker, previousConfiguration string
	previousErr := tx.QueryRowContext(ctx, "SELECT endpoint, checker_key, configuration_json FROM targets WHERE id = ?", target.ID).Scan(&previousEndpoint, &previousChecker, &previousConfiguration)
	if previousErr != nil && !errors.Is(previousErr, sql.ErrNoRows) {
		return fmt.Errorf("read existing Target: %w", previousErr)
	}
	if previousErr == nil && (previousEndpoint != redact.RedactString(target.Endpoint) || previousChecker != string(target.CheckerKey) || previousConfiguration != configuration) {
		// A host key pin belongs to the exact configured target identity. Any
		// endpoint, checker, or checker-configuration change requires a fresh
		// application-side observation before the next SSH collection.
		if _, err := tx.ExecContext(ctx, "DELETE FROM target_ssh_fingerprints WHERE target_id = ?", target.ID); err != nil {
			return fmt.Errorf("invalidate Target SSH fingerprint: %w", err)
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO targets(id, name, checker_key, endpoint, configuration_json, credential_profile_id, enabled, transport_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name, checker_key=excluded.checker_key, endpoint=excluded.endpoint, configuration_json=excluded.configuration_json, credential_profile_id=excluded.credential_profile_id, enabled=excluded.enabled, transport_json=excluded.transport_json, updated_at=excluded.updated_at`,
		target.ID, target.Name, target.CheckerKey, redact.RedactString(target.Endpoint), configuration, target.CredentialProfileID, boolInt(target.Enabled), transport, timestamp(target.CreatedAt), timestamp(target.UpdatedAt))
	if err != nil {
		return fmt.Errorf("save Target: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit Target: %w", err)
	}
	return nil
}

// GetTargetSSHFingerprint returns the application-approved host-key pin. A
// Target may exist without a pin; that is represented by an empty string and
// is intentionally not an error so callers can fail closed at the transport
// boundary with a useful first-use diagnostic.
func (s *Store) GetTargetSSHFingerprint(ctx context.Context, targetID string) (string, error) {
	var fingerprint sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT f.fingerprint FROM targets AS t LEFT JOIN target_ssh_fingerprints AS f ON f.target_id = t.id WHERE t.id = ?`, targetID).Scan(&fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get Target SSH fingerprint: %w", err)
	}
	if !fingerprint.Valid {
		return "", nil
	}
	return fingerprint.String, nil
}

// SaveTargetSSHFingerprint stores an approved pin. Replacing an existing pin
// requires an explicit revocation/re-enrolment operation; silently rotating a
// host key would defeat the changed-key rejection invariant.
func (s *Store) SaveTargetSSHFingerprint(ctx context.Context, targetID, fingerprint string) error {
	if strings.TrimSpace(targetID) == "" {
		return errors.New("Target ID is required")
	}
	canonical, err := domain.NormalizeSSHFingerprint(fingerprint)
	if err != nil {
		return err
	}
	var existing sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT f.fingerprint FROM targets AS t LEFT JOIN target_ssh_fingerprints AS f ON f.target_id = t.id WHERE t.id = ?`, targetID).Scan(&existing); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("check Target SSH fingerprint: %w", err)
	}
	if existing.Valid && strings.TrimSpace(existing.String) != "" && !domain.SSHFingerprintsEqual(existing.String, canonical) {
		return ErrTargetFingerprintPinned
	}
	now := timestamp(time.Now())
	_, err = s.db.ExecContext(ctx, `INSERT INTO target_ssh_fingerprints(target_id, fingerprint, created_at, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(target_id) DO UPDATE SET fingerprint=excluded.fingerprint, updated_at=excluded.updated_at`, targetID, canonical, now, now)
	if err != nil {
		return fmt.Errorf("save Target SSH fingerprint: %w", err)
	}
	return nil
}

func (s *Store) DeleteTarget(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM targets WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete Target: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListCredentialProfiles(ctx context.Context) ([]domain.CredentialProfile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, provider_ref, account_hint, created_at, updated_at FROM credential_profiles ORDER BY name, id`)
	if err != nil {
		return nil, fmt.Errorf("list Credential Profiles: %w", err)
	}
	defer rows.Close()
	profiles := make([]domain.CredentialProfile, 0)
	for rows.Next() {
		var profile domain.CredentialProfile
		var created, updated string
		if err := rows.Scan(&profile.ID, &profile.Name, &profile.Kind, &profile.ProviderRef, &profile.AccountHint, &created, &updated); err != nil {
			return nil, fmt.Errorf("scan Credential Profile: %w", err)
		}
		profile.CreatedAt, err = parseTimestamp(created)
		if err != nil {
			return nil, err
		}
		profile.UpdatedAt, err = parseTimestamp(updated)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, profile)
	}
	return profiles, rows.Err()
}

func (s *Store) GetCredentialProfile(ctx context.Context, id string) (domain.CredentialProfile, error) {
	var profile domain.CredentialProfile
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id, name, kind, provider_ref, account_hint, created_at, updated_at FROM credential_profiles WHERE id = ?`, id).Scan(&profile.ID, &profile.Name, &profile.Kind, &profile.ProviderRef, &profile.AccountHint, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.CredentialProfile{}, ErrNotFound
	}
	if err != nil {
		return domain.CredentialProfile{}, fmt.Errorf("get Credential Profile: %w", err)
	}
	profile.CreatedAt, err = parseTimestamp(created)
	if err != nil {
		return domain.CredentialProfile{}, err
	}
	profile.UpdatedAt, err = parseTimestamp(updated)
	return profile, err
}

func (s *Store) SaveCredentialProfile(ctx context.Context, profile domain.CredentialProfile) error {
	if profile.ID == "" || profile.ProviderRef == "" {
		return errors.New("Credential Profile ID and provider reference are required")
	}
	if profile.CreatedAt.IsZero() {
		profile.CreatedAt = time.Now().UTC()
	}
	if profile.UpdatedAt.IsZero() {
		profile.UpdatedAt = profile.CreatedAt
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO credential_profiles(id, name, kind, provider_ref, account_hint, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, provider_ref=excluded.provider_ref, account_hint=excluded.account_hint, updated_at=excluded.updated_at`,
		profile.ID, profile.Name, profile.Kind, profile.ProviderRef, redact.RedactString(profile.AccountHint), timestamp(profile.CreatedAt), timestamp(profile.UpdatedAt))
	if err != nil {
		return fmt.Errorf("save Credential Profile: %w", err)
	}
	return nil
}

func (s *Store) DeleteCredentialProfile(ctx context.Context, id string) error {
	var references int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM targets WHERE credential_profile_id = ?", id).Scan(&references); err != nil {
		return fmt.Errorf("check Credential Profile references: %w", err)
	}
	if references > 0 {
		return fmt.Errorf("credential profile is referenced by %d Target(s)", references)
	}
	result, err := s.db.ExecContext(ctx, "DELETE FROM credential_profiles WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete Credential Profile: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateRun(ctx context.Context, run domain.Run, targets []domain.Target) error {
	if run.ID == "" || len(targets) == 0 {
		return errors.New("run ID and at least one Target are required")
	}
	if run.State == "" {
		run.State = domain.RunQueued
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin run: %w", err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO runs(id, scope, state, started_at, overall_status, immutable, created_at) VALUES (?, ?, ?, ?, ?, 0, ?)`, run.ID, run.Scope, run.State, timestamp(run.StartedAt), domain.NormalizeStatus(run.OverallStatus), timestamp(time.Now().UTC()))
	if err != nil {
		return fmt.Errorf("create run: %w", err)
	}
	for _, target := range targets {
		targetJSON, marshalErr := safeJSON(target)
		if marshalErr != nil {
			return fmt.Errorf("snapshot Target %s: %w", target.ID, marshalErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO run_targets(run_id, target_id, target_json) VALUES (?, ?, ?)`, run.ID, target.ID, targetJSON); err != nil {
			return fmt.Errorf("add Target %s to run: %w", target.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit run creation: %w", err)
	}
	return nil
}

func (s *Store) MarkRunRunning(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, "UPDATE runs SET state = ? WHERE id = ? AND immutable = 0 AND state = ?", domain.RunRunning, id, domain.RunQueued)
	if err != nil {
		return fmt.Errorf("mark run running: %w", err)
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) FinalizeRun(ctx context.Context, id string, state domain.RunState, results []domain.Result, completedAt time.Time) error {
	if !state.Active() && state == "" {
		state = domain.RunCompleted
	}
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin run finalization: %w", err)
	}
	defer tx.Rollback()
	if err := s.finalizeTx(ctx, tx, id, state, results, completedAt, "Run finalized"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit run finalization: %w", err)
	}
	return nil
}

func (s *Store) finalizeTx(ctx context.Context, tx *sql.Tx, id string, state domain.RunState, results []domain.Result, completedAt time.Time, missingReason string) error {
	var currentState string
	var immutable int
	if err := tx.QueryRowContext(ctx, "SELECT state, immutable FROM runs WHERE id = ?", id).Scan(&currentState, &immutable); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("read run before finalization: %w", err)
	}
	if immutable != 0 || !domain.RunState(currentState).Active() {
		return ErrImmutable
	}

	var runTargetCount int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(1) FROM run_targets WHERE run_id = ?", id).Scan(&runTargetCount); err != nil {
		return err
	}
	byTarget := make(map[string]domain.Result, len(results))
	for _, result := range results {
		result = result.Safe()
		result.RunID = id
		if result.CompletedAt.IsZero() {
			result.CompletedAt = completedAt
		}
		byTarget[result.TargetID] = result
	}
	rows, err := tx.QueryContext(ctx, "SELECT target_id, target_json FROM run_targets WHERE run_id = ?", id)
	if err != nil {
		return fmt.Errorf("read run Targets: %w", err)
	}
	defer rows.Close()
	statuses := make([]domain.HealthStatus, 0, runTargetCount)
	for rows.Next() {
		var targetID, targetJSON string
		if err := rows.Scan(&targetID, &targetJSON); err != nil {
			return err
		}
		result, ok := byTarget[targetID]
		if !ok {
			var target domain.Target
			if err := json.Unmarshal([]byte(targetJSON), &target); err != nil {
				return fmt.Errorf("decode Target snapshot: %w", err)
			}
			result = domain.UnknownResult(id, target, missingReason, completedAt)
		}
		result = result.Safe()
		resultJSON, err := safeJSON(result)
		if err != nil {
			return fmt.Errorf("encode Result %s: %w", targetID, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE run_targets SET result_json = ?, result_status = ?, started_at = ?, completed_at = ? WHERE run_id = ? AND target_id = ?`, resultJSON, result.Status, timestamp(result.StartedAt), timestamp(result.CompletedAt), id, targetID); err != nil {
			return fmt.Errorf("persist Result %s: %w", targetID, err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM findings WHERE run_id = ? AND target_id = ?", id, targetID); err != nil {
			return err
		}
		for index, finding := range result.Findings {
			findingJSON, err := safeJSON(finding)
			if err != nil {
				return fmt.Errorf("encode Finding %s: %w", targetID, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO findings(run_id, target_id, finding_index, finding_json) VALUES (?, ?, ?, ?)", id, targetID, index, findingJSON); err != nil {
				return fmt.Errorf("persist Finding %s: %w", targetID, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM measurements WHERE run_id = ? AND target_id = ?", id, targetID); err != nil {
			return err
		}
		for index, measurement := range result.Measurements {
			measurementJSON, err := safeJSON(measurement)
			if err != nil {
				return fmt.Errorf("encode Measurement %s: %w", targetID, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO measurements(run_id, target_id, measurement_index, measurement_json) VALUES (?, ?, ?, ?)", id, targetID, index, measurementJSON); err != nil {
				return fmt.Errorf("persist Measurement %s: %w", targetID, err)
			}
		}
		statuses = append(statuses, result.Status)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(statuses) != runTargetCount {
		return errors.New("run Target set changed during finalization")
	}
	overall := domain.AggregateStatus(statuses...)
	if state.Active() {
		state = domain.RunCompleted
	}
	if _, err := tx.ExecContext(ctx, "UPDATE runs SET state = ?, completed_at = ?, overall_status = ?, immutable = 1 WHERE id = ? AND immutable = 0", state, timestamp(completedAt), overall, id); err != nil {
		return fmt.Errorf("close run: %w", err)
	}
	return nil
}

func (s *Store) GetRun(ctx context.Context, id string) (domain.RunSnapshot, error) {
	var run domain.Run
	var state, scope, started, overall string
	var completedNull sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, scope, state, started_at, completed_at, overall_status FROM runs WHERE id = ?`, id).Scan(&run.ID, &scope, &state, &started, &completedNull, &overall)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RunSnapshot{}, ErrNotFound
	}
	if err != nil {
		return domain.RunSnapshot{}, fmt.Errorf("get run: %w", err)
	}
	run.Scope, run.State, run.OverallStatus = domain.RunScope(scope), domain.RunState(state), domain.NormalizeStatus(domain.HealthStatus(overall))
	run.StartedAt, err = parseTimestamp(started)
	if err != nil {
		return domain.RunSnapshot{}, err
	}
	if completedNull.Valid {
		run.CompletedAt, err = parseTimestamp(completedNull.String)
		if err != nil {
			return domain.RunSnapshot{}, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT target_json, result_json FROM run_targets WHERE run_id = ? ORDER BY target_id`, id)
	if err != nil {
		return domain.RunSnapshot{}, err
	}
	defer rows.Close()
	snapshot := domain.RunSnapshot{Run: run, Targets: make([]domain.Target, 0), Results: make([]domain.Result, 0)}
	for rows.Next() {
		var targetJSON string
		var resultJSON sql.NullString
		if err := rows.Scan(&targetJSON, &resultJSON); err != nil {
			return domain.RunSnapshot{}, err
		}
		var target domain.Target
		if err := json.Unmarshal([]byte(targetJSON), &target); err != nil {
			return domain.RunSnapshot{}, fmt.Errorf("decode run Target: %w", err)
		}
		snapshot.Targets = append(snapshot.Targets, target)
		if resultJSON.Valid {
			var result domain.Result
			if err := json.Unmarshal([]byte(resultJSON.String), &result); err != nil {
				return domain.RunSnapshot{}, fmt.Errorf("decode run Result: %w", err)
			}
			snapshot.Results = append(snapshot.Results, result.Safe())
		}
	}
	return snapshot, rows.Err()
}

func (s *Store) ListRuns(ctx context.Context, limit int) ([]domain.Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, scope, state, started_at, completed_at, overall_status FROM runs ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]domain.Run, 0)
	for rows.Next() {
		var run domain.Run
		var scope, state, started, overall string
		var completed sql.NullString
		if err := rows.Scan(&run.ID, &scope, &state, &started, &completed, &overall); err != nil {
			return nil, err
		}
		run.Scope, run.State, run.OverallStatus = domain.RunScope(scope), domain.RunState(state), domain.NormalizeStatus(domain.HealthStatus(overall))
		run.StartedAt, err = parseTimestamp(started)
		if err != nil {
			return nil, err
		}
		if completed.Valid {
			run.CompletedAt, err = parseTimestamp(completed.String)
			if err != nil {
				return nil, err
			}
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (s *Store) RecoverActiveRuns(ctx context.Context, now time.Time) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id FROM runs WHERE immutable = 0 AND state IN (?, ?, ?)", domain.RunQueued, domain.RunRunning, domain.RunPersisting)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.finalizeTx(ctx, tx, id, domain.RunInterrupted, nil, now, "Interrupted by application restart"); err != nil {
			return fmt.Errorf("recover run %s: %w", id, err)
		}
	}
	return tx.Commit()
}

func (s *Store) ApplyRetention(ctx context.Context, now time.Time) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cutoff := now.Add(-90 * 24 * time.Hour)
	_, err := s.db.ExecContext(ctx, `DELETE FROM runs
WHERE immutable = 1 AND completed_at IS NOT NULL AND
      (completed_at < ? OR id NOT IN (SELECT id FROM runs WHERE immutable = 1 ORDER BY started_at DESC, id DESC LIMIT 500))`, timestamp(cutoff))
	if err != nil {
		return fmt.Errorf("apply history retention: %w", err)
	}
	return nil
}

func (s *Store) Dashboard(ctx context.Context) (int, int, bool, error) {
	var targets, profiles, active int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM targets").Scan(&targets); err != nil {
		return 0, 0, false, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM credential_profiles").Scan(&profiles); err != nil {
		return 0, 0, false, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM runs WHERE immutable = 0 AND state IN (?, ?, ?)", domain.RunQueued, domain.RunRunning, domain.RunPersisting).Scan(&active); err != nil {
		return 0, 0, false, err
	}
	return targets, profiles, active > 0, nil
}

// AppendActivity persists the display-safe local timeline in the same SQLite
// database as Targets and Run Snapshots. The report service has already
// redacted the event, but this boundary repeats the inexpensive text redaction
// so callers cannot accidentally write credential-shaped values directly.
func (s *Store) AppendActivity(ctx context.Context, event report.ActivityEvent) error {
	if strings.TrimSpace(event.ID) == "" {
		return errors.New("activity event ID is required")
	}
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	redactor := security.DefaultRedactor()
	_, err := s.db.ExecContext(ctx, `INSERT INTO activity_events(id, kind, title, detail, run_id, target_id, at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO NOTHING`,
		redactor.String(event.ID),
		redactor.String(event.Kind),
		redactor.String(event.Title),
		redactor.String(event.Detail),
		redactor.String(event.RunID),
		redactor.String(event.TargetID),
		timestamp(event.At))
	if err != nil {
		return fmt.Errorf("append activity event: %w", err)
	}
	return nil
}

// ListActivity returns the persisted local timeline in newest-first order.
func (s *Store) ListActivity(ctx context.Context) ([]report.ActivityEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, title, detail, run_id, target_id, at FROM activity_events ORDER BY at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list activity events: %w", err)
	}
	defer rows.Close()
	events := make([]report.ActivityEvent, 0)
	for rows.Next() {
		var event report.ActivityEvent
		var at string
		if err := rows.Scan(&event.ID, &event.Kind, &event.Title, &event.Detail, &event.RunID, &event.TargetID, &at); err != nil {
			return nil, fmt.Errorf("scan activity event: %w", err)
		}
		event.At, err = parseTimestamp(at)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate activity events: %w", err)
	}
	return events, nil
}

type scanner interface{ Scan(...any) error }

func scanTarget(row scanner) (domain.Target, error) {
	var target domain.Target
	var configuration, transport, created, updated, sshFingerprint string
	var enabled int
	if err := row.Scan(&target.ID, &target.Name, &target.CheckerKey, &target.Endpoint, &configuration, &target.CredentialProfileID, &enabled, &transport, &created, &updated, &sshFingerprint); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Target{}, ErrNotFound
		}
		return domain.Target{}, fmt.Errorf("scan Target: %w", err)
	}
	if err := json.Unmarshal([]byte(configuration), &target.Configuration); err != nil {
		return domain.Target{}, fmt.Errorf("decode Target configuration: %w", err)
	}
	if err := json.Unmarshal([]byte(transport), &target.Transport); err != nil {
		return domain.Target{}, fmt.Errorf("decode Target transport: %w", err)
	}
	// Legacy/configuration-entered fingerprints are never trusted. Only the
	// dedicated application-owned row can populate the worker-facing pin.
	target.Transport.SSHFingerprint = strings.TrimSpace(sshFingerprint)
	stripUnapprovedSSHFingerprintConfiguration(target.Configuration)
	target.Enabled = enabled != 0
	var err error
	target.CreatedAt, err = parseTimestamp(created)
	if err != nil {
		return domain.Target{}, err
	}
	target.UpdatedAt, err = parseTimestamp(updated)
	return target, err
}

func stripUnapprovedSSHFingerprintConfiguration(configuration map[string]string) {
	for key := range configuration {
		normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(key))
		switch normalized {
		case "sshfingerprint", "pinnedsshfingerprint":
			delete(configuration, key)
		}
	}
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return map[string]string{}
	}
	output := make(map[string]string, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}

func safeJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	redacted, err := redact.RedactJSON(data)
	if err != nil {
		return "", err
	}
	return string(redacted), nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func timestamp(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }

func parseTimestamp(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", value, err)
	}
	return parsed, nil
}
