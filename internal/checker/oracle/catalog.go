package oracle

import (
	"fmt"
	"strings"
)

type QueryID string

const (
	QueryMinimal             QueryID = "minimal"
	QueryIdentity            QueryID = "identity"
	QueryInstance            QueryID = "instance"
	QueryDatabase            QueryID = "database"
	QueryContainers          QueryID = "containers"
	QueryTablespaces         QueryID = "tablespaces"
	QueryTablespacesFallback QueryID = "tablespaces_fallback"
	QueryFRA                 QueryID = "fra"
	QueryAccounts            QueryID = "accounts"
	QueryDatabaseIdentity            = QueryIdentity
	QueryInstanceState               = QueryInstance
	QueryCDBPDB                      = QueryContainers
	QueryTablespaceUsage             = QueryTablespaces
	QueryFlashRecoveryArea           = QueryFRA
	QueryAccountStatus               = QueryAccounts
)

type QuerySpec struct {
	ID      QueryID
	SQL     string
	Purpose string
	Columns []string
}

var oracleSystemAccountNames = []string{
	"SYS",
	"SYSTEM",
	"OUTLN",
	"DBSNMP",
	"APPQOSSYS",
	"AQADM",
	"ORACLE_OCM",
	"XS$NULL",
	"OJVMSYS",
	"SYSKM",
	"SYSBACKUP",
	"SYSDG",
	"AUDSYS",
	"DIP",
	"GSMADMIN_INTERNAL",
	"GSMCATUSER",
	"GSMUSER",
	"WMSYS",
	"XDB",
	"ANONYMOUS",
	"CTXSYS",
	"ORDDATA",
	"ORDPLUGINS",
	"SI_INFORMTN_SCHEMA",
	"MDSYS",
	"OLAPSYS",
	"MDDATA",
	"SPATIAL_WFS_ADMIN_USR",
	"SPATIAL_CSW_ADMIN_USR",
	"LBACSYS",
	"DVSYS",
	"DVF",
	"APEX_PUBLIC_USER",
	"FLOWS_FILES",
	"SYS$UMF",
	"SYSRAC",
	"GGSYS",
	"DBSFWUSER",
	"REMOTE_SCHEDULER_AGENT",
	"ORDSYS",
}

func oracleAccountExclusionClause() string {
	quoted := make([]string, 0, len(oracleSystemAccountNames))
	for _, username := range oracleSystemAccountNames {
		quoted = append(quoted, "'"+username+"'")
	}
	return "username NOT IN (" + strings.Join(quoted, ", ") + ")"
}

func oracleAccountsSQL() string {
	return "SELECT username, account_status, expiry_date, lock_date, profile " +
		"FROM dba_users WHERE " + oracleAccountExclusionClause()
}

func oracleTablespacesFallbackSQL() string {
	return "SELECT df.tablespace_name, " +
		"LEAST(100, GREATEST(0, NVL(ROUND((df.allocated_bytes - NVL(fs.free_bytes, 0)) / NULLIF(df.max_bytes, 0) * 100, 2), 0))) AS used_percent " +
		"FROM (" +
		"SELECT tablespace_name, SUM(bytes) AS allocated_bytes, " +
		"SUM(CASE WHEN autoextensible = 'YES' AND maxbytes > 0 THEN maxbytes ELSE bytes END) AS max_bytes " +
		"FROM dba_data_files GROUP BY tablespace_name" +
		") df LEFT JOIN (" +
		"SELECT tablespace_name, SUM(bytes) AS free_bytes FROM dba_free_space GROUP BY tablespace_name" +
		") fs ON fs.tablespace_name = df.tablespace_name " +
		"ORDER BY df.tablespace_name"
}

// DefaultQuerySpecs is the complete executable Oracle query set. Keeping SQL
// in source, rather than accepting it from Target configuration or the UI,
// makes the read-only policy reviewable and testable.
func DefaultQuerySpecs() []QuerySpec {
	return []QuerySpec{
		{ID: QueryMinimal, Purpose: "minimal connection test", SQL: "SELECT 1 AS health_check FROM dual", Columns: []string{"health_check"}},
		{ID: QueryIdentity, Purpose: "Oracle version banner", SQL: "SELECT banner FROM v$version WHERE banner LIKE 'Oracle%'", Columns: []string{"banner"}},
		{ID: QueryInstance, Purpose: "instance state and identity", SQL: "SELECT instance_name, status, database_status, host_name, version FROM v$instance", Columns: []string{"instance_name", "status", "database_status", "host_name", "version"}},
		{ID: QueryDatabase, Purpose: "database role and open mode", SQL: "SELECT name, dbid, open_mode, database_role, log_mode, cdb FROM v$database", Columns: []string{"name", "dbid", "open_mode", "database_role", "log_mode", "cdb"}},
		{ID: QueryContainers, Purpose: "container and PDB state", SQL: "SELECT con_id, name, open_mode, restricted, open_time FROM v$pdbs ORDER BY con_id", Columns: []string{"con_id", "name", "open_mode", "restricted", "open_time"}},
		{ID: QueryTablespaces, Purpose: "tablespace usage", SQL: "SELECT tablespace_name, used_percent FROM dba_tablespace_usage_metrics", Columns: []string{"tablespace_name", "used_percent"}},
		{ID: QueryTablespacesFallback, Purpose: "tablespace usage compatibility fallback", SQL: oracleTablespacesFallbackSQL(), Columns: []string{"tablespace_name", "used_percent"}},
		{ID: QueryFRA, Purpose: "flash recovery area usage", SQL: "SELECT name, space_limit, space_used, space_reclaimable, number_of_files FROM v$recovery_file_dest", Columns: []string{"name", "space_limit", "space_used", "space_reclaimable", "number_of_files"}},
		{ID: QueryAccounts, Purpose: "database account status", SQL: oracleAccountsSQL(), Columns: []string{"username", "account_status", "expiry_date", "lock_date", "profile"}},
	}
}

type CompiledQueryCatalog struct {
	specs []QuerySpec
	byID  map[QueryID]QuerySpec
}

func CompileQueryCatalog(specs []QuerySpec) (CompiledQueryCatalog, error) {
	if len(specs) == 0 {
		return CompiledQueryCatalog{}, fmt.Errorf("query catalog cannot be empty")
	}
	compiled := CompiledQueryCatalog{specs: make([]QuerySpec, 0, len(specs)), byID: make(map[QueryID]QuerySpec, len(specs))}
	for _, spec := range specs {
		if strings.TrimSpace(string(spec.ID)) == "" {
			return CompiledQueryCatalog{}, fmt.Errorf("query ID is required")
		}
		if _, exists := compiled.byID[spec.ID]; exists {
			return CompiledQueryCatalog{}, fmt.Errorf("duplicate query ID %q", spec.ID)
		}
		if err := ValidateSelectOnly(spec.SQL); err != nil {
			return CompiledQueryCatalog{}, fmt.Errorf("query %q: %w", spec.ID, err)
		}
		copySpec := spec
		copySpec.Columns = append([]string(nil), spec.Columns...)
		compiled.specs = append(compiled.specs, copySpec)
		compiled.byID[spec.ID] = copySpec
	}
	return compiled, nil
}

func (c CompiledQueryCatalog) Lookup(id QueryID) (QuerySpec, bool) {
	spec, ok := c.byID[id]
	if !ok {
		return QuerySpec{}, false
	}
	spec.Columns = append([]string(nil), spec.Columns...)
	return spec, true
}

// SQL intentionally takes a QueryID, never a free-form statement.
func (c CompiledQueryCatalog) SQL(id QueryID) (string, bool) {
	spec, ok := c.Lookup(id)
	if !ok {
		return "", false
	}
	return spec.SQL, true
}

func (c CompiledQueryCatalog) Specs() []QuerySpec {
	result := make([]QuerySpec, len(c.specs))
	for index, spec := range c.specs {
		result[index] = spec
		result[index].Columns = append([]string(nil), spec.Columns...)
	}
	return result
}

func (c CompiledQueryCatalog) IDs() []QueryID {
	ids := make([]QueryID, 0, len(c.specs))
	for _, spec := range c.specs {
		ids = append(ids, spec.ID)
	}
	return ids
}

// ValidateSelectOnly is deliberately conservative. It accepts SELECT and
// read-only CTE statements, rejects semicolon-separated statements, and
// rejects write/DDL/control keywords outside quoted strings and comments.
func ValidateSelectOnly(statement string) error {
	tokens, err := sqlTokens(statement)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return fmt.Errorf("SQL statement is empty")
	}
	first := strings.ToUpper(tokens[0])
	if first != "SELECT" && first != "WITH" {
		return fmt.Errorf("only SELECT statements are allowed")
	}
	for _, token := range tokens {
		upper := strings.ToUpper(token)
		if upper == ";" {
			return fmt.Errorf("multiple SQL statements are not allowed")
		}
		switch upper {
		case "INSERT", "UPDATE", "DELETE", "MERGE", "UPSERT", "REPLACE", "ALTER", "DROP", "TRUNCATE", "CREATE", "GRANT", "REVOKE", "COMMIT", "ROLLBACK", "SAVEPOINT", "BEGIN", "DECLARE", "EXEC", "EXECUTE", "CALL", "SET":
			return fmt.Errorf("statement contains forbidden SQL operation %q", token)
		}
	}
	return nil
}

func sqlTokens(statement string) ([]string, error) {
	var tokens []string
	for index := 0; index < len(statement); {
		switch statement[index] {
		case ' ', '\t', '\r', '\n':
			index++
		case '-':
			if index+1 < len(statement) && statement[index+1] == '-' {
				index += 2
				for index < len(statement) && statement[index] != '\n' {
					index++
				}
				continue
			}
			index++
		case '/':
			if index+1 < len(statement) && statement[index+1] == '*' {
				end := strings.Index(statement[index+2:], "*/")
				if end < 0 {
					return nil, fmt.Errorf("unterminated SQL comment")
				}
				index += end + 4
				continue
			}
			tokens = append(tokens, "/")
			index++
		case '\'':
			index++
			closed := false
			for index < len(statement) {
				if statement[index] == '\'' {
					if index+1 < len(statement) && statement[index+1] == '\'' {
						index += 2
						continue
					}
					index++
					closed = true
					break
				}
				index++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated SQL string")
			}
		case '"':
			index++
			closed := false
			for index < len(statement) {
				if statement[index] == '"' {
					if index+1 < len(statement) && statement[index+1] == '"' {
						index += 2
						continue
					}
					index++
					closed = true
					break
				}
				index++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted identifier")
			}
		default:
			if statement[index] == ';' {
				tokens = append(tokens, ";")
				index++
				continue
			}
			start := index
			for index < len(statement) && !strings.ContainsRune(" \t\r\n(),;", rune(statement[index])) {
				index++
			}
			if start == index {
				index++
				continue
			}
			tokens = append(tokens, statement[start:index])
		}
	}
	return tokens, nil
}
