// Package policy contains the low-level read-only execution gates shared by
// all built-in Health Checkers. It intentionally exposes named operations,
// rather than generic transport methods, so a future adapter cannot turn a
// configuration field into a remote write primitive.
package policy

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var ErrForbidden = errors.New("operation is forbidden by read-only policy")

type Violation struct {
	Boundary  string
	Operation string
	Reason    string
}

func (v Violation) Error() string {
	if v.Reason == "" {
		return fmt.Sprintf("%s operation %q is forbidden by read-only policy", v.Boundary, v.Operation)
	}
	return fmt.Sprintf("%s operation %q is forbidden by read-only policy: %s", v.Boundary, v.Operation, v.Reason)
}

func violation(boundary, operation, reason string) error {
	return fmt.Errorf("%w: %v", ErrForbidden, Violation{Boundary: boundary, Operation: operation, Reason: reason})
}

// HTTPMethodPolicy allows ordinary read methods and only explicitly reviewed
// authentication POSTs. A reviewed endpoint is an exact path plus review ID;
// there is no generic "allow writes" switch.
type HTTPMethodPolicy struct {
	ReviewedAuthentication []ReviewedAuthenticationEndpoint
}

type ReviewedAuthenticationEndpoint struct {
	Path     string
	ReviewID string
}

type HTTPEndpointKind string

const (
	HTTPReadEndpoint           HTTPEndpointKind = "read"
	HTTPAuthenticationEndpoint HTTPEndpointKind = "authentication"
)

type HTTPRequest struct {
	Method       string
	Path         string
	EndpointKind HTTPEndpointKind
	ReviewID     string
}

func DefaultHTTPMethodPolicy() HTTPMethodPolicy {
	return HTTPMethodPolicy{}
}

func (p HTTPMethodPolicy) Authorize(request HTTPRequest) error {
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	switch method {
	case "GET", "HEAD", "OPTIONS":
		return nil
	case "POST":
		if request.EndpointKind != HTTPAuthenticationEndpoint {
			return violation("HTTP", method, "only reviewed authentication endpoints may use POST")
		}
		for _, endpoint := range p.ReviewedAuthentication {
			if endpoint.Path != "" && endpoint.ReviewID != "" && endpoint.Path == request.Path && endpoint.ReviewID == request.ReviewID {
				return nil
			}
		}
		return violation("HTTP", method, "authentication endpoint is not explicitly reviewed")
	default:
		return violation("HTTP", method, "state-changing methods are not exposed")
	}
}

func (p HTTPMethodPolicy) HasGlobalVerificationBypass() bool { return false }

// TargetTransportPolicy is deliberately per Target. The warning is required
// whenever an exception is enabled, making risk visible in configuration and
// in the frontend mapping.
type TargetTransportPolicy struct {
	TargetID          string
	VerifyTLS         bool
	AllowInsecureHTTP bool
	AllowInsecureTLS  bool
	Warning           string
}

func ValidateTargetTransport(target TargetTransportPolicy) error {
	if strings.TrimSpace(target.TargetID) == "" {
		return errors.New("Target ID is required for transport policy")
	}
	if (target.AllowInsecureHTTP || target.AllowInsecureTLS) && strings.TrimSpace(target.Warning) == "" {
		return errors.New("insecure transport exceptions require a persistent warning")
	}
	return nil
}

func RiskMarked(target TargetTransportPolicy) bool {
	return target.AllowInsecureHTTP || target.AllowInsecureTLS
}

// QueryCatalog is a copied, immutable-at-the-call-site catalog. The SQL text
// is validated once at construction and callers can only request a named key.
type QueryCatalog struct{ queries map[string]string }

func NewQueryCatalog(queries map[string]string) (QueryCatalog, error) {
	copyQueries := make(map[string]string, len(queries))
	for name, statement := range queries {
		if strings.TrimSpace(name) == "" {
			return QueryCatalog{}, errors.New("SQL catalog key is required")
		}
		if err := ValidateSelectOnly(statement); err != nil {
			return QueryCatalog{}, fmt.Errorf("query %q: %w", name, err)
		}
		copyQueries[name] = statement
	}
	return QueryCatalog{queries: copyQueries}, nil
}

func (c QueryCatalog) Query(name string) (string, error) {
	statement, ok := c.queries[name]
	if !ok {
		return "", fmt.Errorf("%w: SQL query %q is not in the compiled catalog", ErrForbidden, name)
	}
	return statement, nil
}

func (c QueryCatalog) Keys() []string {
	keys := make([]string, 0, len(c.queries))
	for key := range c.queries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var forbiddenSQLWords = map[string]struct{}{
	"INSERT": {}, "UPDATE": {}, "DELETE": {}, "MERGE": {}, "UPSERT": {},
	"ALTER": {}, "DROP": {}, "TRUNCATE": {}, "CREATE": {}, "GRANT": {},
	"REVOKE": {}, "COMMIT": {}, "ROLLBACK": {}, "SAVEPOINT": {}, "CALL": {},
	"EXEC": {}, "EXECUTE": {}, "BEGIN": {}, "DECLARE": {}, "LOCK": {},
	"PURGE": {}, "FLASHBACK": {}, "RENAME": {}, "ANALYZE": {},
}

// ValidateSelectOnly is intentionally stricter than a SQL parser: comments,
// statement separators and SELECT ... FOR UPDATE are rejected, while quoted
// strings are scanned without treating their content as SQL verbs.
func ValidateSelectOnly(statement string) error {
	if strings.TrimSpace(statement) == "" {
		return errors.New("SQL statement is empty")
	}
	words, hasForUpdate, err := sqlWords(statement)
	if err != nil {
		return err
	}
	if len(words) == 0 || (words[0] != "SELECT" && words[0] != "WITH") {
		return errors.New("only SELECT statements are permitted")
	}
	if words[0] == "WITH" {
		foundSelect := false
		for _, word := range words[1:] {
			if word == "SELECT" {
				foundSelect = true
				break
			}
		}
		if !foundSelect {
			return errors.New("WITH statement must contain a SELECT")
		}
	}
	for _, word := range words {
		if _, forbidden := forbiddenSQLWords[word]; forbidden {
			return fmt.Errorf("SQL verb %q is not permitted", word)
		}
	}
	if hasForUpdate {
		return errors.New("locking SELECT statements are not permitted")
	}
	return nil
}

func sqlWords(statement string) ([]string, bool, error) {
	var words []string
	forUpdate := false
	for i := 0; i < len(statement); {
		switch statement[i] {
		case '\'', '"':
			quote := statement[i]
			closed := false
			i++
			for i < len(statement) {
				if statement[i] == quote {
					if i+1 < len(statement) && statement[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, false, errors.New("unterminated SQL quoted value")
			}
		case '-', '/':
			if i+1 < len(statement) && ((statement[i] == '-' && statement[i+1] == '-') || (statement[i] == '/' && statement[i+1] == '*')) {
				return nil, false, errors.New("SQL comments are not permitted")
			}
			i++
		case ';':
			return nil, false, errors.New("SQL statement separators are not permitted")
		default:
			if isSQLWordChar(statement[i]) {
				start := i
				for i < len(statement) && isSQLWordChar(statement[i]) {
					i++
				}
				words = append(words, strings.ToUpper(statement[start:i]))
				continue
			}
			i++
		}
	}
	for i := 0; i+2 < len(words); i++ {
		if words[i] == "FOR" && words[i+1] == "UPDATE" {
			forUpdate = true
			break
		}
	}
	return words, forUpdate, nil
}

func isSQLWordChar(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '$' || char == '#'
}

// SSH commands are selected by name from an immutable catalog. No method in
// this package accepts a raw shell command for execution.
type SSHCommand string

const (
	SSHMemorySummary       SSHCommand = "memory.summary"
	SSHFilesystemUsage     SSHCommand = "filesystem.usage"
	SSHZFSStatus           SSHCommand = "zfs.status"
	SSHOracleFilesystem    SSHCommand = "oracle.filesystem"
	SSHFabricReadOnlyState SSHCommand = "fabric.readonly-state"
	SSHADReplication       SSHCommand = "ad.replication"
)

type SSHCommandCatalog struct{ commands map[SSHCommand]string }

func DefaultSSHCommandCatalog() SSHCommandCatalog {
	return SSHCommandCatalog{commands: map[SSHCommand]string{
		SSHMemorySummary:       "free -b",
		SSHFilesystemUsage:     "df -P",
		SSHZFSStatus:           "zpool list",
		SSHOracleFilesystem:    "df -P",
		SSHFabricReadOnlyState: "switchshow",
		SSHADReplication:       "repadmin /showrepl",
	}}
}

func NewSSHCommandCatalog(commands map[SSHCommand]string) (SSHCommandCatalog, error) {
	copyCommands := make(map[SSHCommand]string, len(commands))
	for name, command := range commands {
		if name == "" || strings.TrimSpace(command) == "" {
			return SSHCommandCatalog{}, errors.New("SSH command name and command are required")
		}
		if err := validateFixedCommand(command); err != nil {
			return SSHCommandCatalog{}, fmt.Errorf("command %q: %w", name, err)
		}
		copyCommands[name] = command
	}
	return SSHCommandCatalog{commands: copyCommands}, nil
}

func (c SSHCommandCatalog) Resolve(command SSHCommand) (string, error) {
	value, ok := c.commands[command]
	if !ok {
		return "", fmt.Errorf("%w: SSH command %q is not allowlisted", ErrForbidden, command)
	}
	return value, nil
}

func (c SSHCommandCatalog) Keys() []SSHCommand {
	keys := make([]SSHCommand, 0, len(c.commands))
	for key := range c.commands {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func validateFixedCommand(command string) error {
	if strings.ContainsAny(command, "\r\n;&|><`") || strings.Contains(command, "$(") || strings.Contains(command, "${") {
		return errors.New("shell interpolation or command chaining is not permitted")
	}
	return nil
}

// ValidateRawSSHCommand always rejects raw command input. It exists as a
// named policy seam so checker packages cannot accidentally add a permissive
// escape hatch later.
func ValidateRawSSHCommand(command string) error {
	return violation("SSH", command, "use a named immutable command from the catalog")
}

type SFTPOperation string

const (
	SFTPList SFTPOperation = "list"
	SFTPStat SFTPOperation = "stat"
	SFTPRead SFTPOperation = "read"
)

func AuthorizeSFTP(operation SFTPOperation) error {
	switch operation {
	case SFTPList, SFTPStat, SFTPRead:
		return nil
	default:
		return violation("SFTP", string(operation), "only list, stat, and read are exposed")
	}
}

func ValidateRemotePath(path string) error {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "\r\n\x00") {
		return errors.New("remote path must be non-empty and free of control characters")
	}
	return nil
}

type PowerShellScriptID string

const (
	PowerShellMemoryCIM PowerShellScriptID = "memory.cim.read"
	PowerShellADProbe   PowerShellScriptID = "ad.probe.read"
)

var embeddedPowerShell = map[PowerShellScriptID]string{
	PowerShellMemoryCIM: "Get-CimInstance -ClassName Win32_OperatingSystem | Select-Object TotalVisibleMemorySize,FreePhysicalMemory",
	PowerShellADProbe:   "Get-ADDomainController -Filter * | Select-Object HostName,Site,IsGlobalCatalog",
}

func EmbeddedPowerShell(id PowerShellScriptID) (string, error) {
	script, ok := embeddedPowerShell[id]
	if !ok {
		return "", fmt.Errorf("%w: PowerShell script %q is not embedded", ErrForbidden, id)
	}
	if err := ValidatePowerShellScript(script); err != nil {
		return "", err
	}
	return script, nil
}

var forbiddenPowerShell = regexp.MustCompile(`(?i)(invoke-expression|\biex\b|start-process|invoke-command|remove-item|set-content|out-file|restart-computer|stop-service|set-service|new-item|add-content)`)

func ValidatePowerShellScript(script string) error {
	if strings.TrimSpace(script) == "" {
		return errors.New("PowerShell script is empty")
	}
	if strings.Contains(script, "$(") || strings.Contains(script, "${") || strings.Contains(script, "`$(") || strings.Contains(script, ";&") || strings.Contains(script, "&") {
		return errors.New("PowerShell interpolation is not permitted")
	}
	if forbiddenPowerShell.MatchString(script) {
		return errors.New("PowerShell script contains a state-changing or dynamic execution verb")
	}
	return nil
}
