package migrations

import "embed"

// FS contains the migrations shipped with the executable. The application
// never discovers or imports files from a developer workspace.
//
//go:embed *.sql
var FS embed.FS
