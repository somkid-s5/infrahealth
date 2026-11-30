package oracle

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	goora "github.com/sijms/go-ora/v2"
)

// PureGoDatabaseConnector is the production database boundary for Oracle.
// go-ora speaks the Oracle wire protocol without Oracle Instant Client; the
// checker still receives only the narrow Database interface and the compiled
// SELECT-only catalog.
type PureGoDatabaseConnector struct {
	catalog CompiledQueryCatalog
}

func NewPureGoDatabaseConnector(catalog CompiledQueryCatalog) DatabaseConnector {
	if len(catalog.specs) == 0 {
		catalog, _ = CompileQueryCatalog(DefaultQuerySpecs())
	}
	return PureGoDatabaseConnector{catalog: catalog}
}

func (c PureGoDatabaseConnector) Connect(ctx context.Context, target Target, credential DatabaseCredential) (Database, error) {
	if strings.TrimSpace(target.Host) == "" || target.Port < 1 || target.Port > 65535 {
		return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("Oracle target endpoint is invalid")}
	}
	if strings.TrimSpace(target.ServiceName) == "" && strings.TrimSpace(target.SID) == "" {
		return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("Oracle service name or SID is required")}
	}
	if strings.TrimSpace(credential.Username) == "" {
		return nil, ProbeError{Kind: ErrorAuthentication, Err: errors.New("Oracle database username is required")}
	}

	connectionString := buildPureGoConnectionString(target, credential)
	database, err := sql.Open("oracle", connectionString)
	if err != nil {
		// Do not return the driver error: it may contain a connection string or
		// server detail that is not safe for diagnostics.
		return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("pure-Go Oracle connection could not be opened")}
	}
	if err := database.PingContext(ctx); err != nil {
		_ = database.Close()
		if errors.Is(err, context.Canceled) {
			return nil, ProbeError{Kind: ErrorCancelled, Err: errors.New("Oracle connection was cancelled")}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ProbeError{Kind: ErrorTimeout, Err: errors.New("Oracle connection timed out")}
		}
		kind := kindOf(err)
		return nil, ProbeError{Kind: kind, Err: errors.New("pure-Go Oracle connection failed")}
	}
	adapter := NewSQLDatabaseAdapterWithCatalog(database, c.catalog)
	if adapter == nil {
		_ = database.Close()
		return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("compiled Oracle catalog is unavailable")}
	}
	return adapter, nil
}

var _ DatabaseConnector = PureGoDatabaseConnector{}

func buildPureGoConnectionString(target Target, credential DatabaseCredential) string {
	service := strings.TrimSpace(target.ServiceName)
	if service == "" {
		service = strings.TrimSpace(target.SID)
	}
	timeout := target.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	seconds := strconv.FormatInt(int64((timeout+time.Second-1)/time.Second), 10)
	return goora.BuildUrl(target.Host, target.Port, service, credential.Username, credential.Password, map[string]string{
		"CONNECTION TIMEOUT": seconds,
		"TIMEOUT":            seconds,
		"ENCRYPTION":         "REQUIRED",
		"DATA INTEGRITY":     "REQUIRED",
	})
}
