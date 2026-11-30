package oracle

import (
	"context"
	"database/sql"
	"fmt"
)

// SQLDB is the narrow database/sql surface required by the checker. A
// pure-Go Oracle driver can be registered by the application and wrapped here
// without importing an Oracle client or leaking database/sql into checker
// logic and tests.
type SQLDB interface {
	PingContext(context.Context) error
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	Close() error
}

type SQLDatabaseAdapter struct {
	db      SQLDB
	catalog CompiledQueryCatalog
}

func NewSQLDatabaseAdapter(db SQLDB) Database {
	if db == nil {
		return nil
	}
	catalog, _ := CompileQueryCatalog(DefaultQuerySpecs())
	return SQLDatabaseAdapter{db: db, catalog: catalog}
}

// NewSQLDatabaseAdapterWithCatalog is the only way to provide a non-default
// catalog. The adapter still executes only the exact SQL text compiled into
// that catalog; a caller cannot smuggle an arbitrary SELECT through Query.
func NewSQLDatabaseAdapterWithCatalog(db SQLDB, catalog CompiledQueryCatalog) Database {
	if db == nil || len(catalog.specs) == 0 {
		return nil
	}
	return SQLDatabaseAdapter{db: db, catalog: catalog}
}

func (a SQLDatabaseAdapter) Ping(ctx context.Context) error { return a.db.PingContext(ctx) }

func (a SQLDatabaseAdapter) Query(ctx context.Context, spec QuerySpec) ([]Row, error) {
	compiled, ok := a.catalog.Lookup(spec.ID)
	if !ok || compiled.SQL != spec.SQL {
		return nil, fmt.Errorf("query %q is not present in the compiled Oracle catalog", spec.ID)
	}
	rows, err := a.db.QueryContext(ctx, spec.SQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]Row, 0)
	for rows.Next() {
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for index := range values {
			destinations[index] = &values[index]
		}
		if err := rows.Scan(destinations...); err != nil {
			return result, err
		}
		row := make(Row, len(columns))
		for index, column := range columns {
			row[column] = values[index]
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func (a SQLDatabaseAdapter) Close() error { return a.db.Close() }
