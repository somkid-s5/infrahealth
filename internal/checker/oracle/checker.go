package oracle

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	SchemaVersion  = "oracle.result.v1"
	CheckerVersion = "oracle-checker/1.0"
)

type Dependencies struct {
	Database DatabaseConnector
	Listener ListenerProbe
	SSH      SSHConnector
	Catalog  CompiledQueryCatalog
	Now      func() time.Time
}

type Checker struct {
	database DatabaseConnector
	listener ListenerProbe
	ssh      SSHConnector
	catalog  CompiledQueryCatalog
	now      func() time.Time
}

func NewChecker(dependencies Dependencies) *Checker {
	catalog := dependencies.Catalog
	if len(catalog.specs) == 0 {
		catalog, _ = CompileQueryCatalog(DefaultQuerySpecs())
	}
	listener := dependencies.Listener
	if listener == nil {
		listener = TCPListenerProbe{}
	}
	now := dependencies.Now
	if now == nil {
		now = time.Now
	}
	return &Checker{database: dependencies.Database, listener: listener, ssh: dependencies.SSH, catalog: catalog, now: now}
}

func (c *Checker) Key() string { return "oracle" }

func (c *Checker) Validate(target Target) []ValidationError { return ValidateTarget(target) }

type ConnectionResult struct {
	Status            HealthStatus `json:"status"`
	ListenerReachable bool         `json:"listenerReachable"`
	DatabaseReachable bool         `json:"databaseReachable"`
	MinimalQueryOK    bool         `json:"minimalQueryOk"`
	Summary           string       `json:"summary"`
	Diagnostics       []Diagnostic `json:"diagnostics,omitempty"`
}

func (c *Checker) TestConnection(ctx context.Context, target Target, credentials Credentials) ConnectionResult {
	connection := ConnectionResult{Status: StatusUnknown}
	// A connection test probes only the Oracle listener and database. SSH pins
	// and filesystem settings are required for a full collection, but must not
	// prevent this database-only read-only check from running.
	connectionTarget := target
	connectionTarget.SSH = nil
	connectionTarget.Filesystems = nil
	connectionTarget.Filesystem = nil
	if validation := ValidateTarget(connectionTarget); len(validation) > 0 {
		for _, item := range validation {
			connection.Diagnostics = append(connection.Diagnostics, Diagnostic{Stage: "validation", Code: item.Code, Message: sanitizeText(item.Error()), Recoverable: false})
		}
		connection.Summary = "Target configuration is invalid"
		return connection
	}
	ctx, cancel := contextForTarget(ctx, target.Timeout)
	defer cancel()

	if c.listener == nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("listener", ProbeError{Kind: ErrorUnavailable}, false))
	} else if err := c.listener.Probe(ctx, target.Host, target.Port); err != nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("listener", ensureKind(err, ErrorListener), true))
	} else {
		connection.ListenerReachable = true
	}

	if c.database == nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database", ProbeError{Kind: ErrorUnavailable}, false))
		connection.Summary = "Oracle listener or database is unavailable"
		connection.Status = connectionStatus(connection)
		return connection
	}
	database, err := c.database.Connect(ctx, target, credentials.Database)
	if err != nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database", err, true))
		connection.Summary = "Oracle listener or database is unavailable"
		connection.Status = connectionStatus(connection)
		return connection
	}
	if database == nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database", ProbeError{Kind: ErrorUnavailable}, false))
		connection.Summary = "Oracle listener or database is unavailable"
		connection.Status = connectionStatus(connection)
		return connection
	}
	defer database.Close()
	if err := database.Ping(ctx); err != nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database", err, true))
		connection.Summary = "Oracle database did not respond to a read-only ping"
		connection.Status = connectionStatus(connection)
		return connection
	}
	connection.DatabaseReachable = true
	minimal, ok := c.catalog.Lookup(QueryMinimal)
	if !ok {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database.query.minimal", ProbeError{Kind: ErrorUnknown}, false))
		connection.Summary = "The compiled minimal query is unavailable"
		connection.Status = connectionStatus(connection)
		return connection
	}
	if _, err := database.Query(ctx, minimal); err != nil {
		connection.Diagnostics = append(connection.Diagnostics, diagnosticFor("database.query.minimal", err, true))
	} else {
		connection.MinimalQueryOK = true
	}
	connection.Status = connectionStatus(connection)
	if connection.Status == StatusOK {
		connection.Summary = "Oracle listener reachable and minimal SELECT succeeded"
	} else {
		connection.Summary = "Oracle listener or minimal SELECT requires attention"
	}
	return connection
}

func connectionStatus(result ConnectionResult) HealthStatus {
	if result.ListenerReachable && result.DatabaseReachable && result.MinimalQueryOK {
		return StatusOK
	}
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == string(ErrorListener) {
			return StatusCritical
		}
	}
	return StatusUnknown
}

func (c *Checker) Run(ctx context.Context, target Target, credentials Credentials) Result {
	started := c.now().UTC()
	result := Result{
		SchemaVersion:  SchemaVersion,
		CheckerVersion: CheckerVersion,
		Target:         targetSummary(target),
		Status:         StatusUnknown,
		StartedAt:      started,
		Collection:     Collection{Method: "pure-go-sql+fixed-ssh"},
		Measurements:   Measurements{PDBs: []PDBMeasurement{}, Tablespaces: []TablespaceMeasurement{}, Accounts: []AccountMeasurement{}, Filesystems: []FilesystemMeasurement{}},
	}
	if validation := ValidateTarget(target); len(validation) > 0 {
		for _, item := range validation {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Stage: "validation", Code: item.Code, Message: sanitizeText(item.Error()), Recoverable: false})
		}
		result.Partial = true
		result.Findings = append(result.Findings, Finding{Code: "target.invalid", Severity: StatusUnknown, Title: "Target configuration is invalid", Detail: "Oracle checks could not start until the target configuration is corrected", Source: "target"})
		return finishResult(result, c.now())
	}

	var statuses []HealthStatus

	if c.listener == nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("listener", ProbeError{Kind: ErrorUnavailable}, false))
		result.Findings = append(result.Findings, unknownFinding("listener.unavailable", "Listener evidence unavailable", "The Oracle listener probe was not configured"))
		statuses = append(statuses, StatusUnknown)
	} else if err := func() error {
		probeCtx, cancel := contextForTarget(ctx, target.Timeout)
		defer cancel()
		return c.listener.Probe(probeCtx, target.Host, target.Port)
	}(); err != nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("listener", ensureKind(err, ErrorListener), true))
		result.Findings = append(result.Findings, Finding{Code: "listener.unreachable", Severity: StatusCritical, Title: "Oracle listener is unreachable", Detail: "The configured Oracle listener did not accept a read-only reachability probe", Source: "listener"})
		statuses = append(statuses, StatusCritical)
	} else {
		result.Collection.Listener = true
		result.Evidence = append(result.Evidence, Evidence{Source: "listener", Kind: "probe", Name: "tcp", Value: "reachable"})
		statuses = append(statuses, StatusOK)
	}

	type hostCollection struct {
		result Result
		status HealthStatus
	}
	var hostDone chan hostCollection
	if target.SSH != nil {
		hostDone = make(chan hostCollection, 1)
		go func() {
			var host hostCollection
			host.status = c.collectSSH(ctx, &host.result, target, credentials.SSH)
			hostDone <- host
		}()
	}

	if c.database == nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("database", ProbeError{Kind: ErrorUnavailable}, false))
		result.Findings = append(result.Findings, unknownFinding("database.unavailable", "Database evidence unavailable", "The pure-Go Oracle database adapter was not configured"))
		statuses = append(statuses, StatusUnknown)
	} else {
		databaseStatuses := c.collectDatabase(ctx, &result, target, credentials.Database)
		statuses = append(statuses, databaseStatuses...)
	}

	if hostDone != nil {
		host := <-hostDone
		result.Partial = result.Partial || host.result.Partial
		result.Collection.HostFilesystem = host.result.Collection.HostFilesystem
		result.Measurements.Filesystems = append(result.Measurements.Filesystems, host.result.Measurements.Filesystems...)
		result.Findings = append(result.Findings, host.result.Findings...)
		result.Diagnostics = append(result.Diagnostics, host.result.Diagnostics...)
		result.Evidence = append(result.Evidence, host.result.Evidence...)
		statuses = append(statuses, host.status)
	}

	thresholds := target.Thresholds.withDefaults()
	statuses = append(statuses, evaluateMeasurementsAt(&result, thresholds, started)...)
	if len(statuses) == 0 {
		statuses = append(statuses, StatusUnknown)
	}
	result.Status = WorstStatus(statuses...)
	if result.Partial && result.Status == StatusOK {
		result.Status = StatusUnknown
	}
	result.Summary = summarizeWithThresholdsAt(result, thresholds, started)
	return finishResult(result, c.now())
}

func (c *Checker) collectDatabase(ctx context.Context, result *Result, target Target, credential DatabaseCredential) []HealthStatus {
	connect := func() (Database, error) {
		connectCtx, cancelConnect := contextForTarget(ctx, target.Timeout)
		defer cancelConnect()
		return c.database.Connect(connectCtx, target, credential)
	}
	database, err := connect()
	if transientProbeError(err) && waitForProbeRetry(ctx) {
		database, err = connect()
		if err == nil {
			result.Evidence = append(result.Evidence, Evidence{Source: "database", Kind: "retry", Name: "connect", Value: "Connection recovered on the second attempt"})
		}
	}
	if err != nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.connect", err, true))
		result.Findings = append(result.Findings, unknownFinding("database.connect", "Database connection unavailable", "Database measurements could not be collected"))
		return []HealthStatus{StatusUnknown}
	}
	if database == nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.connect", ProbeError{Kind: ErrorUnavailable}, false))
		result.Findings = append(result.Findings, unknownFinding("database.connect", "Database connection unavailable", "Database measurements could not be collected"))
		return []HealthStatus{StatusUnknown}
	}
	defer func() {
		if database != nil {
			_ = database.Close()
		}
	}()
	pingCtx, cancelPing := contextForTarget(ctx, target.Timeout)
	err = database.Ping(pingCtx)
	cancelPing()
	if err != nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.ping", err, true))
		result.Findings = append(result.Findings, unknownFinding("database.ping", "Database ping failed", "The database did not respond to a read-only ping"))
		return []HealthStatus{StatusUnknown}
	}
	result.Collection.Database = true

	rowsByQuery := make(map[QueryID][]Row)
	statuses := []HealthStatus{StatusOK}
	query := func(spec QuerySpec) ([]Row, error) {
		attempt := func() ([]Row, error) {
			if database == nil {
				var connectErr error
				database, connectErr = connect()
				if connectErr != nil {
					return nil, connectErr
				}
				if database == nil {
					return nil, ProbeError{Kind: ErrorUnavailable}
				}
			}
			queryCtx, cancel := contextForTarget(ctx, target.Timeout)
			defer cancel()
			return database.Query(queryCtx, spec)
		}
		rows, queryErr := attempt()
		if transientProbeError(queryErr) && waitForProbeRetry(ctx) {
			// A timed-out wire session may be unusable. Retry the same SELECT
			// through a fresh connection, never continue on the damaged session.
			if database != nil {
				_ = database.Close()
				database = nil
			}
			rows, queryErr = attempt()
			if queryErr == nil {
				result.Evidence = append(result.Evidence, Evidence{Source: "database", Kind: "retry", Name: string(spec.ID), Value: "Read-only query recovered using a fresh connection"})
			}
		}
		if transientProbeError(queryErr) && database != nil {
			_ = database.Close()
			database = nil
		}
		return rows, queryErr
	}
	for _, spec := range c.catalog.specs {
		if spec.ID == QueryMinimal || spec.ID == QueryTablespacesFallback {
			continue
		}
		rows, err := query(spec)
		evidenceSpec := spec
		if err != nil && spec.ID == QueryTablespaces && !transientProbeError(err) && ctx.Err() == nil {
			if fallbackSpec, exists := c.catalog.Lookup(QueryTablespacesFallback); exists {
				fallbackRows, fallbackErr := query(fallbackSpec)
				if fallbackErr == nil {
					rows = fallbackRows
					err = nil
					evidenceSpec = fallbackSpec
				} else {
					err = combinedTablespaceQueryError(err, fallbackErr)
				}
			}
		}
		if err != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.query."+string(spec.ID), err, true))
			result.Findings = append(result.Findings, Finding{Code: "database.query." + string(spec.ID), Severity: StatusUnknown, Title: "Database probe incomplete", Detail: "The " + sanitizeText(spec.Purpose) + " measurement was not available", Source: "database"})
			statuses = append(statuses, StatusUnknown)
			continue
		}
		rowsByQuery[spec.ID] = rows
		result.Evidence = append(result.Evidence, Evidence{Source: "database", Kind: "query", Name: string(evidenceSpec.ID), Value: sanitizeText(evidenceSpec.Purpose)})
	}
	if len(rowsByQuery) == 0 {
		result.Partial = true
		return append(statuses, StatusUnknown)
	}

	identity, identityErr := ParseDatabaseIdentity(rowsByQuery[QueryInstance], rowsByQuery[QueryDatabase], rowsByQuery[QueryIdentity])
	if identityErr != nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.identity", ProbeError{Kind: ErrorParse, Err: identityErr}, true))
		statuses = append(statuses, StatusUnknown)
	} else {
		result.Measurements.Database = &identity
	}

	if rows, exists := rowsByQuery[QueryContainers]; exists {
		pdbs, parseErr := ParsePDBs(rows)
		result.Measurements.PDBs = append(result.Measurements.PDBs, pdbs...)
		if parseErr != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.containers", ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			statuses = append(statuses, StatusUnknown)
		}
	}
	if rows, exists := rowsByQuery[QueryTablespaces]; exists {
		tablespaces, parseErr := ParseTablespaces(rows)
		result.Measurements.Tablespaces = append(result.Measurements.Tablespaces, tablespaces...)
		if parseErr != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.tablespaces", ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			statuses = append(statuses, StatusUnknown)
		}
	}
	if rows, exists := rowsByQuery[QueryFRA]; exists {
		fra, parseErr := ParseFRA(rows)
		if parseErr != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.fra", ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			statuses = append(statuses, StatusUnknown)
		} else {
			result.Measurements.FRA = &fra
		}
	}
	if rows, exists := rowsByQuery[QueryAccounts]; exists {
		accounts, parseErr := ParseAccountsAt(rows, c.now())
		result.Measurements.Accounts = append(result.Measurements.Accounts, accounts...)
		if parseErr != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("database.accounts", ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			statuses = append(statuses, StatusUnknown)
		}
	}
	return statuses
}

func combinedTablespaceQueryError(primaryErr, fallbackErr error) error {
	kind := kindOf(fallbackErr)
	if kind == ErrorUnknown {
		kind = kindOf(primaryErr)
	}
	return ProbeError{Kind: kind, Err: fmt.Errorf("tablespace usage query and compatibility fallback failed")}
}

func (c *Checker) collectSSH(ctx context.Context, result *Result, target Target, credential SSHCredential) HealthStatus {
	if c.ssh == nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.connect", ProbeError{Kind: ErrorUnavailable}, false))
		result.Findings = append(result.Findings, unknownFinding("ssh.unavailable", "Host filesystem evidence unavailable", "The fixed read-only SSH adapter was not configured"))
		return StatusUnknown
	}
	connectCtx, cancelConnect := contextForTarget(ctx, target.Timeout)
	session, err := c.ssh.Connect(connectCtx, *target.SSH, credential)
	cancelConnect()
	if err != nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.connect", err, true))
		result.Findings = append(result.Findings, unknownFinding("ssh.connect", "Host filesystem evidence unavailable", "The pinned SSH connection could not be established"))
		return StatusUnknown
	}
	if session == nil {
		result.Partial = true
		result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.connect", ProbeError{Kind: ErrorUnavailable}, false))
		return StatusUnknown
	}
	defer session.Close()
	result.Collection.HostFilesystem = true
	configured := target.allFilesystems()
	status := StatusOK
	if len(configured) == 0 {
		allFilesystems, ok := session.(AllFilesystemSSHSession)
		if !ok {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.filesystems", ProbeError{Kind: ErrorUnavailable}, false))
			result.Findings = append(result.Findings, unknownFinding("ssh.filesystem", "Filesystem evidence unavailable", "The SSH adapter cannot collect host filesystem usage"))
			return StatusUnknown
		}
		readCtx, cancelRead := contextForTarget(ctx, target.Timeout)
		output, err := allFilesystems.ReadAllFilesystems(readCtx)
		cancelRead()
		if err != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.filesystems", err, true))
			result.Findings = append(result.Findings, unknownFinding("ssh.filesystem", "Filesystem evidence unavailable", "Host filesystem usage could not be collected over pinned SSH"))
			return StatusUnknown
		}
		parsed := ParseAllFilesystemUsage(output)
		result.Measurements.Filesystems = append(result.Measurements.Filesystems, parsed.Measurements...)
		if len(parsed.Measurements) > 0 {
			result.Evidence = append(result.Evidence, Evidence{Source: "ssh", Kind: "fixed-command", Name: string(FixedFilesystemUsageAll), Value: "all physical filesystems"})
		}
		for _, parseErr := range parsed.Errors {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.filesystems", ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			status = WorstStatus(status, StatusUnknown)
		}
		if status == StatusUnknown {
			result.Findings = append(result.Findings, unknownFinding("ssh.filesystem", "Filesystem evidence incomplete", "Some host filesystem usage could not be parsed"))
		}
		return status
	}
	for _, filesystem := range configured {
		readCtx, cancelRead := contextForTarget(ctx, target.Timeout)
		output, err := session.ReadFilesystem(readCtx, filesystem.Path)
		cancelRead()
		if err != nil {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.filesystem."+filesystem.Path, err, true))
			result.Findings = append(result.Findings, unknownFinding("ssh.filesystem", "Filesystem evidence unavailable", "The configured filesystem could not be read over pinned SSH"))
			status = WorstStatus(status, StatusUnknown)
			continue
		}
		parsed := ParseFilesystemUsage(output, []FilesystemConfig{filesystem})
		result.Measurements.Filesystems = append(result.Measurements.Filesystems, parsed.Measurements...)
		if len(parsed.Measurements) > 0 {
			result.Evidence = append(result.Evidence, Evidence{Source: "ssh", Kind: "fixed-command", Name: string(FixedFilesystemUsage), Value: filesystem.Path})
		}
		for _, parseErr := range parsed.Errors {
			result.Partial = true
			result.Diagnostics = append(result.Diagnostics, diagnosticFor("ssh.filesystem."+filesystem.Path, ProbeError{Kind: ErrorParse, Err: parseErr}, true))
			status = WorstStatus(status, StatusUnknown)
		}
	}
	return status
}

func evaluateMeasurements(result *Result, thresholds Thresholds) []HealthStatus {
	return evaluateMeasurementsAt(result, thresholds, time.Now().UTC())
}

func evaluateMeasurementsAt(result *Result, thresholds Thresholds, now time.Time) []HealthStatus {
	var statuses []HealthStatus
	if database := result.Measurements.Database; database != nil {
		if !strings.EqualFold(database.DatabaseState, "OPEN") {
			result.Findings = append(result.Findings, Finding{Code: "database.state", Severity: StatusCritical, Title: "Database is not open", Detail: "Oracle instance state is " + sanitizeText(database.DatabaseState), Source: "database"})
			statuses = append(statuses, StatusCritical)
		}
		if database.DatabaseStatus != "" && !strings.EqualFold(database.DatabaseStatus, "ACTIVE") && !strings.EqualFold(database.DatabaseStatus, "NORMAL") {
			result.Findings = append(result.Findings, Finding{Code: "database.status", Severity: StatusWarning, Title: "Database status requires attention", Detail: "Oracle database status is " + sanitizeText(database.DatabaseStatus), Source: "database"})
			statuses = append(statuses, StatusWarning)
		}
		if strings.EqualFold(database.OpenMode, "READ ONLY") {
			result.Findings = append(result.Findings, Finding{Code: "database.read-only", Severity: StatusWarning, Title: "Database is read-only", Detail: "Oracle database open mode is READ ONLY", Source: "database"})
			statuses = append(statuses, StatusWarning)
		} else if database.OpenMode != "" && !strings.EqualFold(database.OpenMode, "READ WRITE") {
			result.Findings = append(result.Findings, Finding{Code: "database.open-mode", Severity: StatusCritical, Title: "Database open mode requires attention", Detail: "Oracle database open mode is " + sanitizeText(database.OpenMode), Source: "database"})
			statuses = append(statuses, StatusCritical)
		}
	}
	// PDB state is collected as inventory, but it is not part of the legacy
	// overall health policy. The legacy checker evaluates the CDB open mode,
	// capacity, account and filesystem metrics; elevating every mounted or
	// restricted PDB here made otherwise healthy targets appear as warnings.
	for _, tablespace := range result.Measurements.Tablespaces {
		severity := thresholdStatus(tablespace.UsedPercent, thresholds.TablespaceWarningPercent, thresholds.TablespaceCriticalPercent)
		if severity != StatusOK {
			result.Findings = append(result.Findings, Finding{Code: "tablespace.usage", Severity: severity, Title: "Tablespace usage is high", Detail: sanitizeText(tablespace.Name) + " is at " + formatPercent(tablespace.UsedPercent), Source: "tablespace"})
			statuses = append(statuses, severity)
		}
	}
	if result.Measurements.FRA != nil {
		severity := thresholdStatus(result.Measurements.FRA.UsedPercent, thresholds.FRAWarningPercent, thresholds.FRACriticalPercent)
		if severity != StatusOK {
			result.Findings = append(result.Findings, Finding{Code: "fra.usage", Severity: severity, Title: "Flash Recovery Area usage is high", Detail: "FRA is at " + formatPercent(result.Measurements.FRA.UsedPercent), Source: "fra"})
			statuses = append(statuses, severity)
		}
	}
	for _, account := range result.Measurements.Accounts {
		if accountRequiresPasswordWarning(account, thresholds, now) {
			result.Findings = append(result.Findings, Finding{Code: "account.password", Severity: StatusWarning, Title: "Database account requires attention", Detail: sanitizeText(account.Username) + " has status " + sanitizeText(account.Status), Source: "accounts"})
			statuses = append(statuses, StatusWarning)
		}
	}
	for _, filesystem := range result.Measurements.Filesystems {
		severity := thresholdStatus(filesystem.UsedPercent, thresholds.FilesystemWarningPercent, thresholds.FilesystemCriticalPercent)
		if severity != StatusOK {
			result.Findings = append(result.Findings, Finding{Code: "filesystem.usage", Severity: severity, Title: "Filesystem usage is high", Detail: sanitizeText(filesystem.Path) + " is at " + formatPercent(filesystem.UsedPercent), Source: "filesystem"})
			statuses = append(statuses, severity)
		}
	}
	return statuses
}

func thresholdStatus(value, warning, critical float64) HealthStatus {
	if value >= critical {
		return StatusCritical
	}
	if value >= warning {
		return StatusWarning
	}
	return StatusOK
}

func unknownFinding(code, title, detail string) Finding {
	return Finding{Code: code, Severity: StatusUnknown, Title: title, Detail: detail, Source: "oracle"}
}

func summarize(result Result) string {
	return summarizeWithThresholds(result, DefaultThresholds())
}

func summarizeWithThresholds(result Result, thresholds Thresholds) string {
	now := result.StartedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return summarizeWithThresholdsAt(result, thresholds, now)
}

func summarizeWithThresholdsAt(result Result, thresholds Thresholds, now time.Time) string {
	listener := "unavailable"
	if result.Collection.Listener {
		listener = "OK"
	}
	databaseState, openMode := "unavailable", "unavailable"
	if result.Measurements.Database != nil {
		databaseState = result.Measurements.Database.DatabaseState
		openMode = result.Measurements.Database.OpenMode
	}
	maxTablespace := 0.0
	tablespaceWarnings := 0
	for _, tablespace := range result.Measurements.Tablespaces {
		maxTablespace = maxFloat(maxTablespace, tablespace.UsedPercent)
		if tablespace.UsedPercent >= thresholds.TablespaceWarningPercent {
			tablespaceWarnings++
		}
	}
	fra := "unavailable"
	if result.Measurements.FRA != nil {
		fra = formatPercent(result.Measurements.FRA.UsedPercent)
	}
	accountWarnings := 0
	for _, account := range result.Measurements.Accounts {
		if accountRequiresPasswordWarning(account, thresholds, now) {
			accountWarnings++
		}
	}
	maxFilesystem := 0.0
	filesystemWarnings := 0
	for _, filesystem := range result.Measurements.Filesystems {
		maxFilesystem = maxFloat(maxFilesystem, filesystem.UsedPercent)
		if filesystem.UsedPercent >= thresholds.FilesystemWarningPercent {
			filesystemWarnings++
		}
	}
	ts, disks := "unavailable", "unavailable"
	if len(result.Measurements.Tablespaces) > 0 {
		ts = fmt.Sprintf("%s (%d warn)", formatPercent(maxTablespace), tablespaceWarnings)
	}
	if len(result.Measurements.Filesystems) > 0 {
		disks = fmt.Sprintf("%s (%d warn)", formatPercent(maxFilesystem), filesystemWarnings)
	}
	passwords := "unavailable"
	accountsCollected := len(result.Measurements.Accounts) > 0
	for _, evidence := range result.Evidence {
		if evidence.Source == "database" && evidence.Name == string(QueryAccounts) {
			accountsCollected = true
		}
	}
	if accountsCollected {
		passwords = fmt.Sprintf("%d warn", accountWarnings)
	}
	return fmt.Sprintf("Listener %s · DB %s/%s · TS max %s · FRA %s · Passwords %s · Disk max %s", listener, sanitizeText(databaseState), sanitizeText(openMode), ts, fra, passwords, disks)
}

func accountRequiresPasswordWarning(account AccountMeasurement, thresholds Thresholds, now time.Time) bool {
	if isOracleSystemAccount(account.Username) {
		return false
	}
	now = now.UTC()
	if strings.Contains(strings.ToUpper(account.Status), "LOCKED") {
		if account.lockAt != nil {
			return !account.lockAt.Before(now.Add(-30 * 24 * time.Hour))
		}
		if account.DaysSinceLock != nil {
			return *account.DaysSinceLock <= 30
		}
		return true
	}
	if account.expiryAt != nil {
		return !account.expiryAt.After(now.Add(time.Duration(thresholds.PasswordWarningDays) * 24 * time.Hour))
	}
	return account.DaysUntilExpiry != nil && *account.DaysUntilExpiry <= thresholds.PasswordWarningDays
}

func finishResult(result Result, completed time.Time) Result {
	result.CompletedAt = completed.UTC()
	if result.StartedAt.IsZero() {
		result.StartedAt = result.CompletedAt
	}
	result.Duration = result.CompletedAt.Sub(result.StartedAt)
	if result.Duration < 0 {
		result.Duration = 0
	}
	if result.Summary == "" {
		result.Summary = summarize(result)
	}
	return result
}

func contextForTarget(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}

func ensureKind(err error, fallback ErrorKind) error {
	if kindOf(err) != ErrorUnknown {
		return err
	}
	return ProbeError{Kind: fallback, Err: err}
}

func formatPercent(value float64) string { return fmt.Sprintf("%.1f%%", value) }

func maxFloat(left, right float64) float64 {
	if right > left {
		return right
	}
	return left
}
